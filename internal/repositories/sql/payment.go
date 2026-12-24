package sql

import (
	"context"
	stdsql "database/sql"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type paymentRow struct {
	ID             string                   `db:"id"`
	OrderID        string                   `db:"order_id"`
	OrderRef       string                   `db:"order_ref"`
	Provider       payment.ProviderEnum     `db:"provider"`
	Purpose        order.PaymentPurposeEnum `db:"purpose"`
	Amount         float64                  `db:"amount"`
	Currency       string                   `db:"currency"`
	Status         payment.StatusEnum       `db:"status"`
	ProviderRef    stdsql.NullString        `db:"provider_ref"`
	SessionRef     string                   `db:"session_ref"`
	RedirectURL    string                   `db:"redirect_url"`
	FailureReason  string                   `db:"failure_reason"`
	RefundedAmount float64                  `db:"refunded_amount"`
	Raw            string                   `db:"raw"`
	PaidAt         sqldb.Time               `db:"paid_at"`
	CreatedAt      sqldb.Time               `db:"created_at"`
	UpdatedAt      sqldb.Time               `db:"updated_at"`
}

type paymentRefundRow struct {
	PaymentID   string     `db:"payment_id"`
	Position    int        `db:"position"`
	Amount      float64    `db:"amount"`
	ProviderRef string     `db:"provider_ref"`
	At          sqldb.Time `db:"at"`
}

func paymentFromDomain(p *payment.Payment) paymentRow {
	return paymentRow{
		ID:             p.ID,
		OrderID:        p.OrderID,
		OrderRef:       p.OrderRef,
		Provider:       p.Provider,
		Purpose:        p.Purpose,
		Amount:         p.Amount,
		Currency:       p.Currency,
		Status:         p.Status,
		ProviderRef:    sqldb.NullString(p.ProviderRef),
		SessionRef:     p.SessionRef,
		RedirectURL:    p.RedirectURL,
		FailureReason:  p.FailureReason,
		RefundedAmount: p.RefundedAmount,
		Raw:            p.Raw,
		PaidAt:         sqldb.T(p.PaidAt),
		CreatedAt:      sqldb.T(p.CreatedAt),
	}
}

func paymentRefundsFromDomain(refunds []payment.Refund) []paymentRefundRow {
	rows := make([]paymentRefundRow, len(refunds))
	for i, rf := range refunds {
		rows[i] = paymentRefundRow{Position: i, Amount: rf.Amount, ProviderRef: rf.ProviderRef, At: sqldb.T(rf.At)}
	}
	return rows
}

func (r *repo) findPayments(ctx context.Context, q string, args ...any) ([]payment.Payment, error) {
	rows, err := sqldb.Select[paymentRow](ctx, r.db, q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]payment.Payment, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
		out[i] = payment.Payment{
			ID:             row.ID,
			OrderID:        row.OrderID,
			OrderRef:       row.OrderRef,
			Provider:       row.Provider,
			Purpose:        row.Purpose,
			Amount:         row.Amount,
			Currency:       row.Currency,
			Status:         row.Status,
			ProviderRef:    row.ProviderRef.String,
			SessionRef:     row.SessionRef,
			RedirectURL:    row.RedirectURL,
			FailureReason:  row.FailureReason,
			RefundedAmount: row.RefundedAmount,
			Raw:            row.Raw,
			PaidAt:         row.PaidAt.Time,
			CreatedAt:      row.CreatedAt.Time,
			UpdatedAt:      row.UpdatedAt.Time,
		}
	}

	refunds, err := selectIn[paymentRefundRow](ctx, r.db,
		`SELECT * FROM payment_refunds WHERE payment_id IN (?) ORDER BY payment_id, position`, ids)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, refunds,
		func(p *payment.Payment) string { return p.ID },
		func(rf *paymentRefundRow) string { return rf.PaymentID },
		func(p *payment.Payment, rows []paymentRefundRow) {
			for _, rf := range rows {
				p.Refunds = append(p.Refunds, payment.Refund{Amount: rf.Amount, ProviderRef: rf.ProviderRef, At: rf.At.Time})
			}
		})
	return out, nil
}

func (r *repo) CreatePayment(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	if err := sqldb.CheckID(p.OrderID); err != nil {
		return nil, err
	}
	if p.ID != "" {
		if err := sqldb.CheckID(p.ID); err != nil {
			return nil, err
		}
	}
	row := paymentFromDomain(p)
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.Insert(ctx, r.db, "payments", &row); err != nil {
			return err
		}
		return sqldb.ReplaceChildren(ctx, r.db, "payment_refunds", "payment_id", row.ID, paymentRefundsFromDomain(p.Refunds))
	})
	if err != nil {
		return nil, err
	}
	return r.GetPaymentByID(ctx, row.ID)
}

func (r *repo) GetPaymentByID(ctx context.Context, id string) (*payment.Payment, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return first(r.findPayments(ctx, `SELECT * FROM payments WHERE id = ?`, id))
}

func (r *repo) GetPaymentsByOrderID(ctx context.Context, orderID string) ([]payment.Payment, error) {
	if err := sqldb.CheckID(orderID); err != nil {
		return nil, err
	}
	return r.findPayments(ctx, `SELECT * FROM payments WHERE order_id = ? ORDER BY created_at DESC, id DESC`, orderID)
}

func (r *repo) UpdatePayment(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	if err := checkIDs(p.ID, p.OrderID); err != nil {
		return nil, err
	}
	row := paymentFromDomain(p)
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.UpdateByID(ctx, r.db, "payments", p.ID, &row); err != nil {
			return err
		}
		return sqldb.ReplaceChildren(ctx, r.db, "payment_refunds", "payment_id", p.ID, paymentRefundsFromDomain(p.Refunds))
	})
	if err != nil {
		return nil, err
	}
	return r.GetPaymentByID(ctx, p.ID)
}
