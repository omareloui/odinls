package order

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

const (
	// MaxProofs caps the payment proofs on one order.
	MaxProofs        = 5
	maxProofNoteLen  = 500
	maxRejectNoteLen = 500
)

var (
	ErrInvalidProof  = errors.New("upload a JPEG, PNG or WebP image, or a PDF")
	ErrTooManyProofs = fmt.Errorf("an order can have at most %d payment proofs", MaxProofs)
	// ErrDepositClosed is a deposit action that doesn't fit the deposit's
	// current status (e.g. a proof for a confirmed deposit).
	ErrDepositClosed = errors.New("the deposit can't be changed at this stage")
)

// proofTypes maps the accepted proof content types to file extensions.
var proofTypes = map[string]string{
	"image/jpeg":      "jpg",
	"image/png":       "png",
	"image/webp":      "webp",
	"application/pdf": "pdf",
}

func isClosed(ord *Order) bool {
	return ord.Status == StatusCanceled || ord.Status == StatusExpired
}

func (s *orderService) AddPaymentProof(ctx context.Context, claims *jwtadapter.AccessClaims, ref string, r io.Reader, note string) (*Order, error) {
	ord, err := s.GetMyOrderByRef(ctx, claims, ref)
	if err != nil {
		return nil, err
	}
	if isClosed(ord) || !ord.Deposit.AcceptsProofs() {
		return nil, ErrDepositClosed
	}
	if len(ord.PaymentProofs) >= MaxProofs {
		return nil, ErrTooManyProofs
	}

	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		if errors.Is(err, io.EOF) {
			return nil, ErrInvalidProof
		}
		return nil, err
	}
	head = head[:n]
	ct := http.DetectContentType(head)
	ext, ok := proofTypes[ct]
	if !ok {
		return nil, ErrInvalidProof
	}

	id := ids.New()
	key := fmt.Sprintf("proofs/%s/%s.%s", ord.ID, id, ext)

	if _, err := s.files.Save(ctx, io.MultiReader(bytes.NewReader(head), r), key); err != nil {
		return nil, err
	}

	note = strings.TrimSpace(note)
	if len([]rune(note)) > maxProofNoteLen {
		note = string([]rune(note)[:maxProofNoteLen])
	}

	// The file is saved outside the transaction; read the order again
	// inside it, since it may have changed meanwhile.
	updated, err := interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		ord, err := s.repo.GetOrderByID(ctx, ord.ID)
		if err != nil {
			return nil, err
		}
		if isClosed(ord) || !ord.Deposit.AcceptsProofs() {
			return nil, ErrDepositClosed
		}
		if len(ord.PaymentProofs) >= MaxProofs {
			return nil, ErrTooManyProofs
		}
		ord.PaymentProofs = append(ord.PaymentProofs, Proof{
			ID: id, FileKey: key, ContentType: ct, Note: note, UploadedAt: time.Now(),
		})
		ord.Deposit.Status = DepositProofSubmitted
		ord.Deposit.RejectionNote = ""

		updated, err := s.repo.UpdateOrderByID(ctx, ord.ID, ord)
		if err != nil {
			return nil, err
		}
		s.publish(ctx, ProofUploaded{Order: updated})
		return updated, nil
	})
	if err != nil {
		if derr := s.files.Delete(context.WithoutCancel(ctx), key); derr != nil {
			logger.FromCtx(ctx).Error("removing an orphan payment proof", zap.String("key", key), zap.Error(derr))
		}
		return nil, err
	}
	return updated, nil
}

func (s *orderService) OpenMyPaymentProof(ctx context.Context, claims *jwtadapter.AccessClaims, ref, proofID string) (io.ReadCloser, *Proof, error) {
	ord, err := s.GetMyOrderByRef(ctx, claims, ref)
	if err != nil {
		return nil, nil, err
	}
	return s.openProof(ctx, ord, proofID)
}

func (s *orderService) OpenPaymentProof(ctx context.Context, claims *jwtadapter.AccessClaims, id, proofID string) (io.ReadCloser, *Proof, error) {
	if !canRead(claims) {
		return nil, nil, errs.ErrForbidden
	}
	ord, err := s.repo.GetOrderByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return s.openProof(ctx, ord, proofID)
}

func (s *orderService) openProof(ctx context.Context, ord *Order, proofID string) (io.ReadCloser, *Proof, error) {
	p, ok := ord.ProofByID(proofID)
	if !ok {
		return nil, nil, errs.ErrDocumentNotFound
	}
	f, err := s.files.Open(ctx, p.FileKey)
	if err != nil {
		return nil, nil, fmt.Errorf("opening proof %q: %w", p.FileKey, errs.ErrDocumentNotFound)
	}
	return f, p, nil
}

func (s *orderService) ConfirmDeposit(ctx context.Context, claims *jwtadapter.AccessClaims, id string) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if isClosed(ord) || !ord.Deposit.AcceptsProofs() {
			return nil, ErrDepositClosed
		}

		ord.ReceivedAmounts = append(ord.ReceivedAmounts, ReceivedAmount{Amount: ord.Deposit.Amount, Date: time.Now()})
		ord.Deposit.Status = DepositConfirmed
		ord.Deposit.RejectionNote = ""
		if ord.Status == StatusPendingConfirmation {
			ord.setStatus(StatusConfirmed, claims.ID, "Deposit received", time.Now())
		}
		updated, err := s.repo.UpdateOrderByID(ctx, id, ord, WithPopulatedClient)
		if err != nil {
			return nil, err
		}
		// One email covers both the deposit and the confirmation.
		s.publish(ctx, DepositReceived{Order: updated})
		return updated, nil
	})
}

func (s *orderService) RejectDepositProof(ctx context.Context, claims *jwtadapter.AccessClaims, id, note string) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if ord.Deposit.Status != DepositProofSubmitted {
			return nil, ErrDepositClosed
		}

		note = strings.TrimSpace(note)
		if len([]rune(note)) > maxRejectNoteLen {
			note = string([]rune(note)[:maxRejectNoteLen])
		}
		ord.Deposit.Status = DepositAwaiting
		ord.Deposit.RejectionNote = note
		updated, err := s.repo.UpdateOrderByID(ctx, id, ord, WithPopulatedClient)
		if err != nil {
			return nil, err
		}
		s.publish(ctx, DepositRejected{Order: updated})
		return updated, nil
	})
}

func (s *orderService) SetDepositPercent(ctx context.Context, claims *jwtadapter.AccessClaims, id string, percent float64) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		if percent < 0 || percent > 100 {
			return nil, errs.ErrInvalidFloat
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		switch ord.Deposit.Status {
		case DepositConfirmed, DepositRefunded, DepositForfeited:
			return nil, ErrDepositClosed
		}
		if isClosed(ord) {
			return nil, ErrDepositClosed
		}

		dep := DepositForPercent(ord.Subtotal(), percent)
		dep.RejectionNote = ord.Deposit.RejectionNote
		if dep.Required() && ord.Deposit.Status == DepositProofSubmitted {
			dep.Status = DepositProofSubmitted
		}
		ord.Deposit = dep
		return s.repo.UpdateOrderByID(ctx, id, ord, WithPopulatedClient)
	})
}
