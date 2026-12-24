// Package customrequest holds customers' requests for one-off pieces: the
// customer describes the piece, staff send a quote, and accepting it places
// a custom order (with a deposit) through the order service.
package customrequest

import (
	"fmt"
	"time"

	"github.com/omareloui/odinls/internal/application/core/product"
)

const (
	// MaxImages caps a request's reference images.
	MaxImages = 5
	// MaxMessages caps a request's message thread.
	MaxMessages = 200
	// MaxMessageLen caps one message, in characters.
	MaxMessageLen = 2000
	// MaxNoteLen caps decline and cancel reasons, in characters.
	MaxNoteLen = 500

	refAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	refSize     = 8
)

type CustomRequest struct {
	ID  string `json:"id" bson:"_id,omitempty"`
	Ref string `json:"ref" bson:"ref"`

	UserID        string `json:"user_id" bson:"user"`
	ClientID      string `json:"client_id" bson:"client"`
	CustomerName  string `json:"customer_name" bson:"customer_name,omitempty"`
	CustomerEmail string `json:"customer_email,omitzero" bson:"customer_email,omitempty"`

	Category    product.CategoryEnum `json:"category" bson:"category"`
	Description string               `json:"description" bson:"description"`
	// ReferenceImages are private: shown only to the customer and staff.
	ReferenceImages []Attachment `json:"reference_images,omitzero" bson:"reference_images,omitempty"`
	// Budget is the customer's free-text budget (optional).
	Budget string `json:"budget,omitzero" bson:"budget,omitempty"`
	// DesiredDate is when the customer would like the piece (optional).
	DesiredDate time.Time `json:"desired_date,omitzero" bson:"desired_date,omitempty"`

	Status StatusEnum `json:"status" bson:"status"`
	Quote  *Quote     `json:"quote,omitzero" bson:"quote,omitempty"`
	// Messages are the customer ↔ staff thread, oldest first.
	Messages []Message `json:"messages,omitzero" bson:"messages,omitempty"`

	// ClosedBy and CloseNote say who declined or canceled the request,
	// and why.
	ClosedBy  ClosedByEnum `json:"closed_by,omitzero" bson:"closed_by,omitempty"`
	CloseNote string       `json:"close_note,omitzero" bson:"close_note,omitempty"`

	// OrderID and OrderRef are the order placed on accepting the quote.
	OrderID    string    `json:"order_id,omitzero" bson:"order,omitempty"`
	OrderRef   string    `json:"order_ref,omitzero" bson:"order_ref,omitempty"`
	AcceptedAt time.Time `json:"accepted_at,omitzero" bson:"accepted_at,omitempty"`

	CreatedAt time.Time `json:"created_at" bson:"created_at"`
	UpdatedAt time.Time `json:"updated_at" bson:"updated_at"`
}

// Quote is the staff's offer for a request.
type Quote struct {
	Price          float64 `json:"price" bson:"price"`
	DepositPercent float64 `json:"deposit_percent" bson:"deposit_percent"`
	// LeadTimeDays is how long crafting takes once the deposit is in.
	LeadTimeDays int       `json:"lead_time_days" bson:"lead_time_days"`
	Note         string    `json:"note,omitzero" bson:"note,omitempty"`
	ValidUntil   time.Time `json:"valid_until" bson:"valid_until"`

	QuotedBy     string    `json:"quoted_by" bson:"quoted_by"`
	QuotedByName string    `json:"quoted_by_name,omitzero" bson:"quoted_by_name,omitempty"`
	QuotedAt     time.Time `json:"quoted_at" bson:"quoted_at"`
}

// DepositAmount is the quoted deposit, rounded up to a whole pound (as the
// order will ask for it).
func (q *Quote) DepositAmount() float64 {
	return depositAmount(q.Price, q.DepositPercent)
}

// Attachment is a private file attached to a request.
type Attachment struct {
	ID          string `json:"id" bson:"id"`
	FileKey     string `json:"-" bson:"file_key"`
	ContentType string `json:"content_type" bson:"content_type"`
}

// Message is one message of a request's thread.
type Message struct {
	ID         string    `json:"id" bson:"id"`
	AuthorID   string    `json:"author_id" bson:"author"`
	AuthorName string    `json:"author_name" bson:"author_name"`
	FromStaff  bool      `json:"from_staff" bson:"from_staff"`
	Body       string    `json:"body" bson:"body"`
	CreatedAt  time.Time `json:"created_at" bson:"created_at"`
}

// RequestInput is what a customer fills in to request a custom piece.
type RequestInput struct {
	Category    product.CategoryEnum `conform:"trim,upper" validate:"required"`
	Description string               `conform:"trim" validate:"required,min=20,max=4000"`
	Budget      string               `conform:"trim" validate:"max=100"`
	DesiredDate time.Time            `validate:"-"`
}

// QuoteInput is what staff fill in to quote a request.
type QuoteInput struct {
	Price          float64   `validate:"gt=0"`
	DepositPercent float64   `validate:"gte=1,lte=100"`
	LeadTimeDays   int       `validate:"gte=1,lte=365"`
	Note           string    `conform:"trim" validate:"max=2000"`
	ValidUntil     time.Time `validate:"required"`
}

func (r *CustomRequest) RefView() string {
	if len(r.Ref) <= 4 {
		return r.Ref
	}
	return fmt.Sprintf("%s-%s", r.Ref[:4], r.Ref[4:])
}

// Title names the request, e.g. "Custom wallets".
func (r *CustomRequest) Title() string {
	if r.Category == "" || r.Category == product.Unknown {
		return "Custom piece"
	}
	return "Custom " + r.Category.View()
}

// expireIfDue moves a quoted request whose quote ran out to expired. It
// reports whether it did.
func (r *CustomRequest) expireIfDue(now time.Time) bool {
	if r.Status != StatusQuoted || r.Quote == nil || !now.After(r.Quote.ValidUntil) {
		return false
	}
	r.Status = StatusExpired
	return true
}

// CanAccept reports whether the customer can accept the quote now.
func (r *CustomRequest) CanAccept() bool {
	return r.Status == StatusQuoted && r.Quote != nil
}

// CanQuote reports whether staff can (re)quote the request.
func (r *CustomRequest) CanQuote() bool {
	switch r.Status {
	case StatusRequested, StatusQuoted, StatusExpired:
		return true
	}
	return false
}

// CustomerCanWithdraw reports whether the customer can still back out:
// cancel the request, or decline its quote.
func (r *CustomRequest) CustomerCanWithdraw() bool {
	return r.CanQuote()
}

// AcceptsMessages reports whether the thread is open.
func (r *CustomRequest) AcceptsMessages() bool {
	return r.Status != StatusCanceled && r.Status != StatusDeclined && len(r.Messages) < MaxMessages
}

// ImageByID returns the reference image with id.
func (r *CustomRequest) ImageByID(id string) (*Attachment, bool) {
	for i := range r.ReferenceImages {
		if r.ReferenceImages[i].ID == id {
			return &r.ReferenceImages[i], true
		}
	}
	return nil, false
}
