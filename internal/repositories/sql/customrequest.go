package sql

import (
	"context"
	stdsql "database/sql"
	"time"

	"github.com/omareloui/odinls/internal/application/core/customrequest"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type requestRow struct {
	ID            string                   `db:"id"`
	Ref           string                   `db:"ref"`
	UserID        string                   `db:"user_id"`
	ClientID      string                   `db:"client_id"`
	CustomerName  string                   `db:"customer_name"`
	CustomerEmail string                   `db:"customer_email"`
	Category      product.CategoryEnum     `db:"category"`
	Description   string                   `db:"description"`
	Budget        string                   `db:"budget"`
	DesiredDate   sqldb.Time               `db:"desired_date"`
	Status        customrequest.StatusEnum `db:"status"`

	QuotePrice          stdsql.NullFloat64 `db:"quote_price"`
	QuoteDepositPercent stdsql.NullFloat64 `db:"quote_deposit_percent"`
	QuoteLeadTimeDays   stdsql.NullInt64   `db:"quote_lead_time_days"`
	QuoteNote           stdsql.NullString  `db:"quote_note"`
	QuoteValidUntil     sqldb.Time         `db:"quote_valid_until"`
	QuoteBy             stdsql.NullString  `db:"quote_by"`
	QuoteByName         stdsql.NullString  `db:"quote_by_name"`
	QuoteQuotedAt       sqldb.Time         `db:"quote_quoted_at"`

	ClosedBy   customrequest.ClosedByEnum `db:"closed_by"`
	CloseNote  string                     `db:"close_note"`
	OrderID    stdsql.NullString          `db:"order_id"`
	OrderRef   string                     `db:"order_ref"`
	AcceptedAt sqldb.Time                 `db:"accepted_at"`
	CreatedAt  sqldb.Time                 `db:"created_at"`
	UpdatedAt  sqldb.Time                 `db:"updated_at"`
}

type requestImageRow struct {
	ID          string `db:"id"`
	RequestID   string `db:"request_id"`
	FileKey     string `db:"file_key"`
	ContentType string `db:"content_type"`
	Position    int    `db:"position"`
}

type requestMessageRow struct {
	ID         string     `db:"id"`
	RequestID  string     `db:"request_id"`
	AuthorID   string     `db:"author_id"`
	AuthorName string     `db:"author_name"`
	FromStaff  bool       `db:"from_staff"`
	Body       string     `db:"body"`
	CreatedAt  sqldb.Time `db:"created_at"`
}

func requestFromDomain(req *customrequest.CustomRequest) requestRow {
	row := requestRow{
		ID:            req.ID,
		Ref:           req.Ref,
		UserID:        req.UserID,
		ClientID:      req.ClientID,
		CustomerName:  req.CustomerName,
		CustomerEmail: req.CustomerEmail,
		Category:      req.Category,
		Description:   req.Description,
		Budget:        req.Budget,
		DesiredDate:   sqldb.T(req.DesiredDate),
		Status:        req.Status,
		ClosedBy:      req.ClosedBy,
		CloseNote:     req.CloseNote,
		OrderID:       sqldb.NullString(req.OrderID),
		OrderRef:      req.OrderRef,
		AcceptedAt:    sqldb.T(req.AcceptedAt),
		CreatedAt:     sqldb.T(req.CreatedAt),
		UpdatedAt:     sqldb.T(req.UpdatedAt),
	}
	if q := req.Quote; q != nil {
		quotedAt := q.QuotedAt
		if quotedAt.IsZero() {
			// A stored quote is one with a quoted_at.
			quotedAt = sqldb.Now()
		}
		row.QuotePrice = stdsql.NullFloat64{Float64: q.Price, Valid: true}
		row.QuoteDepositPercent = stdsql.NullFloat64{Float64: q.DepositPercent, Valid: true}
		row.QuoteLeadTimeDays = stdsql.NullInt64{Int64: int64(q.LeadTimeDays), Valid: true}
		row.QuoteNote = stdsql.NullString{String: q.Note, Valid: true}
		row.QuoteValidUntil = sqldb.T(q.ValidUntil)
		row.QuoteBy = stdsql.NullString{String: q.QuotedBy, Valid: true}
		row.QuoteByName = stdsql.NullString{String: q.QuotedByName, Valid: true}
		row.QuoteQuotedAt = sqldb.T(quotedAt)
	}
	return row
}

func (row *requestRow) toDomain() customrequest.CustomRequest {
	req := customrequest.CustomRequest{
		ID:            row.ID,
		Ref:           row.Ref,
		UserID:        row.UserID,
		ClientID:      row.ClientID,
		CustomerName:  row.CustomerName,
		CustomerEmail: row.CustomerEmail,
		Category:      row.Category,
		Description:   row.Description,
		Budget:        row.Budget,
		DesiredDate:   row.DesiredDate.Time,
		Status:        row.Status,
		ClosedBy:      row.ClosedBy,
		CloseNote:     row.CloseNote,
		OrderID:       row.OrderID.String,
		OrderRef:      row.OrderRef,
		AcceptedAt:    row.AcceptedAt.Time,
		CreatedAt:     row.CreatedAt.Time,
		UpdatedAt:     row.UpdatedAt.Time,
	}
	if !row.QuoteQuotedAt.IsZero() {
		req.Quote = &customrequest.Quote{
			Price:          row.QuotePrice.Float64,
			DepositPercent: row.QuoteDepositPercent.Float64,
			LeadTimeDays:   int(row.QuoteLeadTimeDays.Int64),
			Note:           row.QuoteNote.String,
			ValidUntil:     row.QuoteValidUntil.Time,
			QuotedBy:       row.QuoteBy.String,
			QuotedByName:   row.QuoteByName.String,
			QuotedAt:       row.QuoteQuotedAt.Time,
		}
	}
	return req
}

func requestImagesFromDomain(imgs []customrequest.Attachment) []requestImageRow {
	rows := make([]requestImageRow, len(imgs))
	for i, a := range imgs {
		rows[i] = requestImageRow{ID: a.ID, FileKey: a.FileKey, ContentType: a.ContentType, Position: i}
	}
	return rows
}

func requestMessageFromDomain(m customrequest.Message) requestMessageRow {
	return requestMessageRow{
		ID:         m.ID,
		AuthorID:   m.AuthorID,
		AuthorName: m.AuthorName,
		FromStaff:  m.FromStaff,
		Body:       m.Body,
		CreatedAt:  sqldb.T(m.CreatedAt),
	}
}

func requestMessagesFromDomain(msgs []customrequest.Message) []requestMessageRow {
	rows := make([]requestMessageRow, len(msgs))
	for i, m := range msgs {
		rows[i] = requestMessageFromDomain(m)
	}
	return rows
}

func (r *repo) findRequests(ctx context.Context, q string, args ...any) ([]customrequest.CustomRequest, error) {
	rows, err := sqldb.Select[requestRow](ctx, r.db, q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]customrequest.CustomRequest, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
		out[i] = rows[i].toDomain()
	}

	imgs, err := selectIn[requestImageRow](ctx, r.db,
		`SELECT * FROM custom_request_images WHERE request_id IN (?) ORDER BY request_id, position`, ids)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, imgs,
		func(req *customrequest.CustomRequest) string { return req.ID },
		func(img *requestImageRow) string { return img.RequestID },
		func(req *customrequest.CustomRequest, rows []requestImageRow) {
			for _, img := range rows {
				req.ReferenceImages = append(req.ReferenceImages, customrequest.Attachment{
					ID: img.ID, FileKey: img.FileKey, ContentType: img.ContentType,
				})
			}
		})

	msgs, err := selectIn[requestMessageRow](ctx, r.db,
		`SELECT * FROM custom_request_messages WHERE request_id IN (?) ORDER BY request_id, created_at, id`, ids)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, msgs,
		func(req *customrequest.CustomRequest) string { return req.ID },
		func(m *requestMessageRow) string { return m.RequestID },
		func(req *customrequest.CustomRequest, rows []requestMessageRow) {
			for _, m := range rows {
				req.Messages = append(req.Messages, customrequest.Message{
					ID: m.ID, AuthorID: m.AuthorID, AuthorName: m.AuthorName,
					FromStaff: m.FromStaff, Body: m.Body, CreatedAt: m.CreatedAt.Time,
				})
			}
		})
	return out, nil
}

func (r *repo) checkRequestRefs(req *customrequest.CustomRequest) error {
	if err := checkIDs(req.UserID, req.ClientID); err != nil {
		return err
	}
	if req.OrderID != "" {
		return sqldb.CheckID(req.OrderID)
	}
	return nil
}

func (r *repo) saveRequestChildren(ctx context.Context, req *customrequest.CustomRequest, id string) error {
	if err := sqldb.ReplaceChildren(ctx, r.db, "custom_request_images", "request_id", id, requestImagesFromDomain(req.ReferenceImages)); err != nil {
		return err
	}
	return sqldb.ReplaceChildren(ctx, r.db, "custom_request_messages", "request_id", id, requestMessagesFromDomain(req.Messages))
}

func (r *repo) CreateRequest(ctx context.Context, req *customrequest.CustomRequest) (*customrequest.CustomRequest, error) {
	if err := r.checkRequestRefs(req); err != nil {
		return nil, err
	}
	row := requestFromDomain(req)
	row.ID = ""
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.Insert(ctx, r.db, "custom_requests", &row); err != nil {
			return err
		}
		return r.saveRequestChildren(ctx, req, row.ID)
	})
	if err != nil {
		return nil, err
	}
	return r.GetRequestByID(ctx, row.ID)
}

func (r *repo) GetRequestByID(ctx context.Context, id string) (*customrequest.CustomRequest, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return first(r.findRequests(ctx, `SELECT * FROM custom_requests WHERE id = ?`, id))
}

func (r *repo) GetRequestByRef(ctx context.Context, ref string) (*customrequest.CustomRequest, error) {
	return first(r.findRequests(ctx, `SELECT * FROM custom_requests WHERE ref = ?`, ref))
}

func (r *repo) GetRequests(ctx context.Context, status customrequest.StatusEnum) ([]customrequest.CustomRequest, error) {
	if status == "" {
		return r.findRequests(ctx, `SELECT * FROM custom_requests ORDER BY created_at DESC, id DESC`)
	}
	return r.findRequests(ctx, `SELECT * FROM custom_requests WHERE status = ? ORDER BY created_at DESC, id DESC`, status)
}

func (r *repo) GetRequestsByUserID(ctx context.Context, userID string) ([]customrequest.CustomRequest, error) {
	if err := sqldb.CheckID(userID); err != nil {
		return nil, err
	}
	return r.findRequests(ctx, `SELECT * FROM custom_requests WHERE user_id = ? ORDER BY created_at DESC, id DESC`, userID)
}

// UpdateRequest saves req (its images and messages included) if its row's
// updated_at is still prevUpdatedAt.
func (r *repo) UpdateRequest(ctx context.Context, req *customrequest.CustomRequest, prevUpdatedAt time.Time) (*customrequest.CustomRequest, error) {
	if err := sqldb.CheckID(req.ID); err != nil {
		return nil, err
	}
	if err := r.checkRequestRefs(req); err != nil {
		return nil, err
	}
	row := requestFromDomain(req)
	err := r.tx(ctx, func(ctx context.Context) error {
		curr, err := r.requestUpdatedAt(ctx, req.ID)
		if err != nil {
			return err
		}
		if !curr.Equal(sqldb.Norm(prevUpdatedAt)) {
			return customrequest.ErrConflict
		}
		row.UpdatedAt = sqldb.T(nextStamp(curr))
		if err := sqldb.UpdateByID(ctx, r.db, "custom_requests", req.ID, &row, "updated_at"); err != nil {
			return err
		}
		if err := r.setRequestUpdatedAt(ctx, req.ID, row.UpdatedAt.Time); err != nil {
			return err
		}
		return r.saveRequestChildren(ctx, req, req.ID)
	})
	if err != nil {
		return nil, err
	}
	return r.GetRequestByID(ctx, req.ID)
}

func (r *repo) AddRequestMessage(ctx context.Context, id string, m customrequest.Message) (*customrequest.CustomRequest, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	row := requestMessageFromDomain(m)
	row.RequestID = id
	err := r.tx(ctx, func(ctx context.Context) error {
		curr, err := r.requestUpdatedAt(ctx, id)
		if err != nil {
			return err
		}
		if err := r.setRequestUpdatedAt(ctx, id, nextStamp(curr)); err != nil {
			return err
		}
		return sqldb.Insert(ctx, r.db, "custom_request_messages", &row)
	})
	if err != nil {
		return nil, err
	}
	return r.GetRequestByID(ctx, id)
}

// requestUpdatedAt reads the request's version (its updated_at), locking
// the row for the write that follows.
func (r *repo) requestUpdatedAt(ctx context.Context, id string) (time.Time, error) {
	t, err := sqldb.Get[sqldb.Time](ctx, r.db, `SELECT updated_at FROM custom_requests WHERE id = ?`+r.forUpdate(), id)
	if err != nil {
		return time.Time{}, err
	}
	return t.Time, nil
}

func (r *repo) setRequestUpdatedAt(ctx context.Context, id string, at time.Time) error {
	return sqldb.ExecOne(ctx, r.db, `UPDATE custom_requests SET updated_at = ? WHERE id = ?`, sqldb.T(at), id)
}

// nextStamp is the updated_at of a new version after one stamped prev: now,
// but always later than prev, so two writes in the same microsecond still
// get different versions.
func nextStamp(prev time.Time) time.Time {
	now := sqldb.Now()
	if !now.After(prev) {
		return sqldb.Norm(prev).Add(time.Microsecond)
	}
	return now
}
