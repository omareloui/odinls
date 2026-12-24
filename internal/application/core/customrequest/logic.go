package customrequest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/aidarkhanov/nanoid"
	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

var (
	ErrInvalidImage  = errors.New("upload JPEG, PNG or WebP images")
	ErrTooManyImages = fmt.Errorf("attach at most %d images", MaxImages)
	// ErrClosed is an action that doesn't fit the request's status (e.g.
	// a message on a canceled request, a quote for an accepted one).
	ErrClosed = errors.New("this request can't be changed at this stage")
	// ErrQuoteExpired is accepting a quote past its ValidUntil.
	ErrQuoteExpired = errors.New("this quote has expired; ask the atelier for a new one")
	ErrEmptyMessage = errors.New("write a message first")
	ErrMessageLong  = fmt.Errorf("a message can be at most %d characters", MaxMessageLen)
)

// imageTypes maps the accepted reference image types to file extensions.
var imageTypes = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
}

// ClientLookup finds the client linked to a user. client.ClientService
// implements it.
type ClientLookup interface {
	GetClientByUserID(ctx context.Context, claims *jwtadapter.AccessClaims, userID string) (*client.Client, error)
}

// OrderPlacer places the order of an accepted quote. order.OrderService
// implements it.
type OrderPlacer interface {
	PlaceCustomOrder(ctx context.Context, claims *jwtadapter.AccessClaims, in *order.CustomOrderInput) (*order.Order, error)
}

// Deps are the custom request service's collaborators.
type Deps struct {
	Clients ClientLookup
	Orders  OrderPlacer
	// Files stores reference images (private).
	Files interfaces.FileStore
	// Events gets request events once the write commits; nil drops them.
	Events events.Publisher
	// MinDepositPercent is the least deposit a quote can ask for
	// (product.DefaultCustomMinDepositPercent when 0).
	MinDepositPercent float64
}

type service struct {
	repo       CustomRequestRepository
	tx         interfaces.Transactor
	validator  interfaces.Validator
	sanitizer  interfaces.Sanitizer
	clients    ClientLookup
	orders     OrderPlacer
	files      interfaces.FileStore
	events     events.Publisher
	minDeposit float64
	now        func() time.Time
}

func NewCustomRequestService(repo CustomRequestRepository, tx interfaces.Transactor, validator interfaces.Validator, sanitizer interfaces.Sanitizer, deps Deps) *service {
	minDeposit := deps.MinDepositPercent
	if minDeposit <= 0 || minDeposit > 100 {
		minDeposit = product.DefaultCustomMinDepositPercent
	}
	return &service{
		repo:       repo,
		tx:         interfaces.OrNoTx(tx),
		validator:  validator,
		sanitizer:  sanitizer,
		clients:    deps.Clients,
		orders:     deps.Orders,
		files:      deps.Files,
		events:     events.AfterCommit(deps.Events, interfaces.OrNoTx(tx)),
		minDeposit: minDeposit,
		now:        time.Now,
	}
}

// MinDepositPercent is the least deposit a quote can ask for.
func (s *service) MinDepositPercent(ctx context.Context) float64 {
	return s.minDeposit
}

// canRead reports whether the claims can view all requests.
func canRead(claims *jwtadapter.AccessClaims) bool {
	return claims != nil && claims.IsStaff()
}

// canWrite reports whether the claims can quote, decline and answer
// requests: admins and craftsmen.
func canWrite(claims *jwtadapter.AccessClaims) bool {
	return claims != nil && (claims.Role.IsAdmin() || claims.IsCraftsman())
}

// Customer.

func (s *service) SubmitRequest(ctx context.Context, claims *jwtadapter.AccessClaims, in *RequestInput, images []io.Reader) (*CustomRequest, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	if len(images) > MaxImages {
		return nil, ErrTooManyImages
	}
	if err := s.validateRequest(in); err != nil {
		return nil, err
	}

	cli, err := s.clients.GetClientByUserID(ctx, claims, claims.ID)
	if err != nil {
		return nil, err
	}

	ref, err := nanoid.Generate(refAlphabet, refSize)
	if err != nil {
		return nil, err
	}

	var saved []string
	cleanup := func() {
		for _, key := range saved {
			if derr := s.files.Delete(ctx, key); derr != nil {
				logger.FromCtx(ctx).Error("removing an orphan reference image", zap.String("key", key), zap.Error(derr))
			}
		}
	}

	req := &CustomRequest{
		Ref:           ref,
		UserID:        claims.ID,
		ClientID:      cli.ID,
		CustomerName:  claims.Name.FullName(),
		CustomerEmail: claims.Email,
		Category:      in.Category,
		Description:   in.Description,
		Budget:        in.Budget,
		DesiredDate:   in.DesiredDate,
		Status:        StatusRequested,
	}
	for _, img := range images {
		att, err := s.saveImage(ctx, ref, img)
		if err != nil {
			cleanup()
			return nil, err
		}
		saved = append(saved, att.FileKey)
		req.ReferenceImages = append(req.ReferenceImages, *att)
	}

	// The images are saved outside the transaction.
	created, err := interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*CustomRequest, error) {
		created, err := s.repo.CreateRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		s.publish(ctx, Submitted{Request: created})
		return created, nil
	})
	if err != nil {
		cleanup()
		return nil, err
	}
	return created, nil
}

// validateRequest sanitizes and validates a new request.
func (s *service) validateRequest(in *RequestInput) error {
	if err := s.sanitizer.SanitizeStruct(in); err != nil {
		return errs.ErrSanitizer
	}
	verr := &formmap.ValidationError{Errors: formmap.Errors{}}
	if err := s.validator.Validate(in); err != nil {
		mergeErrs(verr, err)
	}
	if in.Category != "" && !slices.Contains(product.CategoriesEnums(), in.Category) {
		verr.Errors["Category"] = formmap.ValidationField{Tag: "oneof", Field: "Category"}
	}
	if !in.DesiredDate.IsZero() && !in.DesiredDate.After(s.now()) {
		verr.Errors["DesiredDate"] = formmap.ValidationField{Tag: "gt", Param: "today", Field: "DesiredDate"}
	}
	if !verr.IsEmpty() {
		return verr
	}
	return nil
}

func mergeErrs(dst *formmap.ValidationError, src *formmap.ValidationError) {
	for k, v := range src.Errors {
		if _, ok := dst.Errors[k]; !ok {
			dst.Errors[k] = v
		}
	}
}

// saveImage stores a reference image after checking its type.
func (s *service) saveImage(ctx context.Context, ref string, r io.Reader) (*Attachment, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		if errors.Is(err, io.EOF) {
			return nil, ErrInvalidImage
		}
		return nil, err
	}
	head = head[:n]
	ct := http.DetectContentType(head)
	ext, ok := imageTypes[ct]
	if !ok {
		return nil, ErrInvalidImage
	}

	id := ids.New()
	key := fmt.Sprintf("requests/%s/%s.%s", ref, id, ext)
	if _, err := s.files.Save(ctx, io.MultiReader(bytes.NewReader(head), r), key); err != nil {
		return nil, err
	}
	return &Attachment{ID: id, FileKey: key, ContentType: ct}, nil
}

func (s *service) GetMyRequests(ctx context.Context, claims *jwtadapter.AccessClaims) ([]CustomRequest, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	reqs, err := s.repo.GetRequestsByUserID(ctx, claims.ID)
	if err != nil {
		return nil, err
	}
	for i := range reqs {
		s.expire(ctx, &reqs[i])
	}
	return reqs, nil
}

func (s *service) GetMyRequestByRef(ctx context.Context, claims *jwtadapter.AccessClaims, ref string) (*CustomRequest, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	ref = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(ref), "-", ""))
	if ref == "" || len(ref) > refSize {
		return nil, errs.ErrDocumentNotFound
	}
	req, err := s.repo.GetRequestByRef(ctx, ref)
	if err != nil {
		return nil, err
	}
	// Someone else's request is as good as missing.
	if req.UserID != claims.ID {
		return nil, fmt.Errorf("request %q of another user: %w", ref, errs.ErrDocumentNotFound)
	}
	return s.expire(ctx, req), nil
}

// AcceptQuote places the quote's order and marks the request accepted in one
// transaction: either both happen or neither does.
func (s *service) AcceptQuote(ctx context.Context, claims *jwtadapter.AccessClaims, ref string, checkout *order.CheckoutInput) (*CustomRequest, *order.Order, error) {
	var ord *order.Order
	updated, err := interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*CustomRequest, error) {
		updated, placed, err := s.acceptQuote(ctx, claims, ref, checkout)
		ord = placed
		return updated, err
	})
	if err != nil {
		return nil, nil, err
	}
	return updated, ord, nil
}

func (s *service) acceptQuote(ctx context.Context, claims *jwtadapter.AccessClaims, ref string, checkout *order.CheckoutInput) (*CustomRequest, *order.Order, error) {
	req, err := s.GetMyRequestByRef(ctx, claims, ref)
	if err != nil {
		return nil, nil, err
	}
	switch req.Status {
	case StatusQuoted:
	case StatusExpired:
		return nil, nil, ErrQuoteExpired
	default:
		return nil, nil, ErrClosed
	}

	in := &order.CustomOrderInput{
		RequestRef:     req.Ref,
		Name:           req.Title(),
		Category:       req.Category,
		Price:          req.Quote.Price,
		DepositPercent: req.Quote.DepositPercent,
		LeadTimeDays:   req.Quote.LeadTimeDays,
		Checkout:       *checkout,
	}
	// One order per request: accepting again finds the order this token
	// placed.
	in.Checkout.Token = "custom-request:" + req.ID
	ord, err := s.orders.PlaceCustomOrder(ctx, claims, in)
	if err != nil {
		return nil, nil, err
	}

	prev := req.UpdatedAt
	req.Status = StatusAccepted
	req.OrderID = ord.ID
	req.OrderRef = ord.Ref
	req.AcceptedAt = s.now()
	updated, err := s.repo.UpdateRequest(ctx, req, prev)
	if err != nil {
		logger.FromCtx(ctx).Error("marking an accepted custom request",
			zap.String("request", req.ID), zap.String("order", ord.ID), zap.Error(err))
		return nil, nil, err
	}
	s.publish(ctx, Accepted{Request: updated})
	return updated, ord, nil
}

func (s *service) WithdrawMyRequest(ctx context.Context, claims *jwtadapter.AccessClaims, ref, reason string) (*CustomRequest, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*CustomRequest, error) {
		req, err := s.GetMyRequestByRef(ctx, claims, ref)
		if err != nil {
			return nil, err
		}
		if !req.CustomerCanWithdraw() {
			return nil, ErrClosed
		}
		status := StatusCanceled
		if req.Status == StatusQuoted {
			status = StatusDeclined
		}
		return s.close(ctx, req, status, ClosedByCustomer, reason)
	})
}

func (s *service) PostMyMessage(ctx context.Context, claims *jwtadapter.AccessClaims, ref, body string) (*CustomRequest, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*CustomRequest, error) {
		req, err := s.GetMyRequestByRef(ctx, claims, ref)
		if err != nil {
			return nil, err
		}
		return s.postMessage(ctx, claims, req, body, false)
	})
}

func (s *service) OpenMyImage(ctx context.Context, claims *jwtadapter.AccessClaims, ref, imageID string) (io.ReadCloser, *Attachment, error) {
	req, err := s.GetMyRequestByRef(ctx, claims, ref)
	if err != nil {
		return nil, nil, err
	}
	return s.openImage(ctx, req, imageID)
}

// Staff.

func (s *service) GetRequests(ctx context.Context, claims *jwtadapter.AccessClaims, status StatusEnum) ([]CustomRequest, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	if status != "" && !status.IsValid() {
		status = ""
	}
	// Expired quotes are only stored as such once read, so a QUOTED
	// filter must drop the ones that ran out and an EXPIRED one must pick
	// them up.
	query := status
	if status == StatusExpired {
		query = ""
	}
	reqs, err := s.repo.GetRequests(ctx, query)
	if err != nil {
		return nil, err
	}
	out := reqs[:0]
	for i := range reqs {
		s.expire(ctx, &reqs[i])
		if status == "" || reqs[i].Status == status {
			out = append(out, reqs[i])
		}
	}
	return out, nil
}

func (s *service) GetRequestByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string) (*CustomRequest, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	req, err := s.repo.GetRequestByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.expire(ctx, req), nil
}

func (s *service) SendQuote(ctx context.Context, claims *jwtadapter.AccessClaims, id string, in *QuoteInput) (*CustomRequest, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*CustomRequest, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		if err := s.validateQuote(in); err != nil {
			return nil, err
		}
		req, err := s.repo.GetRequestByID(ctx, id)
		if err != nil {
			return nil, err
		}
		s.expire(ctx, req)
		if !req.CanQuote() {
			return nil, ErrClosed
		}

		prev := req.UpdatedAt
		req.Quote = &Quote{
			Price:          in.Price,
			DepositPercent: in.DepositPercent,
			LeadTimeDays:   in.LeadTimeDays,
			Note:           in.Note,
			ValidUntil:     in.ValidUntil,
			QuotedBy:       claims.ID,
			QuotedByName:   claims.Name.FullName(),
			QuotedAt:       s.now(),
		}
		req.Status = StatusQuoted
		updated, err := s.repo.UpdateRequest(ctx, req, prev)
		if err != nil {
			return nil, err
		}
		s.publish(ctx, Quoted{Request: updated})
		return updated, nil
	})
}

func (s *service) validateQuote(in *QuoteInput) error {
	if err := s.sanitizer.SanitizeStruct(in); err != nil {
		return errs.ErrSanitizer
	}
	verr := &formmap.ValidationError{Errors: formmap.Errors{}}
	if err := s.validator.Validate(in); err != nil {
		mergeErrs(verr, err)
	}
	if _, bad := verr.Errors["DepositPercent"]; !bad && in.DepositPercent < s.minDeposit {
		verr.Errors["DepositPercent"] = formmap.ValidationField{
			Tag: "gte", Param: fmt.Sprintf("%g", s.minDeposit), Field: "DepositPercent",
		}
	}
	if !in.ValidUntil.IsZero() && !in.ValidUntil.After(s.now()) {
		verr.Errors["ValidUntil"] = formmap.ValidationField{Tag: "gt", Param: "today", Field: "ValidUntil"}
	}
	if !verr.IsEmpty() {
		return verr
	}
	return nil
}

func (s *service) DeclineRequest(ctx context.Context, claims *jwtadapter.AccessClaims, id, reason string) (*CustomRequest, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*CustomRequest, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		req, err := s.repo.GetRequestByID(ctx, id)
		if err != nil {
			return nil, err
		}
		s.expire(ctx, req)
		if !req.CanQuote() {
			return nil, ErrClosed
		}
		return s.close(ctx, req, StatusDeclined, ClosedByStaff, reason)
	})
}

func (s *service) PostStaffMessage(ctx context.Context, claims *jwtadapter.AccessClaims, id, body string) (*CustomRequest, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*CustomRequest, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		req, err := s.repo.GetRequestByID(ctx, id)
		if err != nil {
			return nil, err
		}
		return s.postMessage(ctx, claims, req, body, true)
	})
}

func (s *service) OpenImage(ctx context.Context, claims *jwtadapter.AccessClaims, id, imageID string) (io.ReadCloser, *Attachment, error) {
	if !canRead(claims) {
		return nil, nil, errs.ErrForbidden
	}
	req, err := s.repo.GetRequestByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return s.openImage(ctx, req, imageID)
}

// Shared.

// expire marks req expired when its quote ran out, saving it on a best
// effort basis (a failed save is retried on the next read).
func (s *service) expire(ctx context.Context, req *CustomRequest) *CustomRequest {
	prev := req.UpdatedAt
	if !req.expireIfDue(s.now()) {
		return req
	}
	if updated, err := s.repo.UpdateRequest(ctx, req, prev); err == nil {
		*req = *updated
	} else if !errors.Is(err, ErrConflict) {
		logger.FromCtx(ctx).Warn("saving an expired custom request",
			zap.String("request", req.ID), zap.Error(err))
	}
	return req
}

func (s *service) close(ctx context.Context, req *CustomRequest, status StatusEnum, by ClosedByEnum, reason string) (*CustomRequest, error) {
	prev := req.UpdatedAt
	req.Status = status
	req.ClosedBy = by
	req.CloseNote = truncate(strings.TrimSpace(reason), MaxNoteLen)
	updated, err := s.repo.UpdateRequest(ctx, req, prev)
	if err != nil {
		return nil, err
	}
	s.publish(ctx, Closed{Request: updated})
	return updated, nil
}

func (s *service) postMessage(ctx context.Context, claims *jwtadapter.AccessClaims, req *CustomRequest, body string, fromStaff bool) (*CustomRequest, error) {
	if !req.AcceptsMessages() {
		return nil, ErrClosed
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, ErrEmptyMessage
	}
	if len([]rune(body)) > MaxMessageLen {
		return nil, ErrMessageLong
	}
	id := ids.New()
	msg := Message{
		ID:         id,
		AuthorID:   claims.ID,
		AuthorName: claims.Name.FullName(),
		FromStaff:  fromStaff,
		Body:       body,
		CreatedAt:  s.now(),
	}
	updated, err := s.repo.AddRequestMessage(ctx, req.ID, msg)
	if err != nil {
		return nil, err
	}
	s.publish(ctx, MessagePosted{Request: updated, Message: msg})
	return s.expire(ctx, updated), nil
}

func (s *service) openImage(ctx context.Context, req *CustomRequest, imageID string) (io.ReadCloser, *Attachment, error) {
	att, ok := req.ImageByID(imageID)
	if !ok {
		return nil, nil, errs.ErrDocumentNotFound
	}
	f, err := s.files.Open(ctx, att.FileKey)
	if err != nil {
		return nil, nil, fmt.Errorf("opening reference image %q: %w", att.FileKey, errs.ErrDocumentNotFound)
	}
	return f, att, nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
