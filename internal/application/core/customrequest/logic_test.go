package customrequest_test

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/client"
	client_mock "github.com/omareloui/odinls/internal/application/core/client/mocks"
	"github.com/omareloui/odinls/internal/application/core/customrequest"
	cr_mock "github.com/omareloui/odinls/internal/application/core/customrequest/mocks"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	order_mock "github.com/omareloui/odinls/internal/application/core/order/mocks"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces/txtest"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	reqID    = "01J00000000000000000000012"
	clientID = "01J00000000000000000000014"
	ref      = "AB12CD34"
)

var (
	customer = &jwtadapter.AccessClaims{ID: "u1", Email: "c@example.com", Role: user.NoAuthority, Name: user.Name{First: "Cus", Last: "Tomer"}}
	stranger = &jwtadapter.AccessClaims{ID: "u2", Role: user.NoAuthority}
	admin    = &jwtadapter.AccessClaims{ID: "a1", Role: user.Admin, Name: user.Name{First: "Ad", Last: "Min"}}
	pngBytes = []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 64))
)

// memFiles is an in-memory interfaces.FileStore.
type memFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (m *memFiles) Save(_ context.Context, r io.Reader, key string) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[key] = b
	return "", nil
}

func (m *memFiles) Open(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[key]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memFiles) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

type deps struct {
	repo    *cr_mock.MockCustomRequestRepository
	clients *client_mock.MockClientService
	orders  *order_mock.MockOrderService
	files   *memFiles
	events  *events.Recorder
	tx      *txtest.Tx
	svc     customrequest.CustomRequestService
}

func newDeps(t *testing.T) *deps {
	d := &deps{
		repo:    cr_mock.NewMockCustomRequestRepository(t),
		clients: client_mock.NewMockClientService(t),
		orders:  order_mock.NewMockOrderService(t),
		files:   &memFiles{files: map[string][]byte{}},
		events:  &events.Recorder{},
		tx:      &txtest.Tx{},
	}
	d.svc = customrequest.NewCustomRequestService(d.repo, d.tx, formmap.NewValidator(), conformadaptor.NewSanitizer(), customrequest.Deps{
		Clients: d.clients, Orders: d.orders, Files: d.files, Events: d.events, MinDepositPercent: 50,
	})
	return d
}

func returnCreated(_ context.Context, r *customrequest.CustomRequest) (*customrequest.CustomRequest, error) {
	r.ID = reqID
	return r, nil
}

func returnUpdated(_ context.Context, r *customrequest.CustomRequest, _ time.Time) (*customrequest.CustomRequest, error) {
	r.UpdatedAt = time.Now()
	return r, nil
}

func eventNames(evs []events.Event) []string {
	out := []string{}
	for _, e := range evs {
		out = append(out, e.EventName())
	}
	return out
}

func validInput() *customrequest.RequestInput {
	return &customrequest.RequestInput{
		Category:    product.Wallets,
		Description: "A bifold wallet in dark brown with my initials on the inside.",
		Budget:      "around 1500",
	}
}

func quoted(validFor time.Duration) *customrequest.CustomRequest {
	return &customrequest.CustomRequest{
		ID: reqID, Ref: ref, UserID: customer.ID, ClientID: clientID,
		Category: product.Wallets, Status: customrequest.StatusQuoted,
		Quote: &customrequest.Quote{
			Price: 1200, DepositPercent: 50, LeadTimeDays: 10,
			ValidUntil: time.Now().Add(validFor),
		},
		UpdatedAt: time.Now().Add(-time.Hour),
	}
}

func requested() *customrequest.CustomRequest {
	return &customrequest.CustomRequest{
		ID: reqID, Ref: ref, UserID: customer.ID, ClientID: clientID,
		Category: product.Wallets, Status: customrequest.StatusRequested,
	}
}

func TestSubmitRequest(t *testing.T) {
	t.Run("needs claims", func(t *testing.T) {
		d := newDeps(t)
		_, err := d.svc.SubmitRequest(t.Context(), nil, validInput(), nil)
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("saves the request and its images", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customer, customer.ID).Return(&client.Client{ID: clientID}, nil)
		d.repo.EXPECT().CreateRequest(mock.Anything, mock.Anything).RunAndReturn(returnCreated)

		req, err := d.svc.SubmitRequest(t.Context(), customer, validInput(), []io.Reader{bytes.NewReader(pngBytes)})
		require.NoError(t, err)
		assert.Equal(t, customrequest.StatusRequested, req.Status)
		assert.Equal(t, customer.ID, req.UserID)
		assert.Equal(t, clientID, req.ClientID)
		assert.Equal(t, "Cus Tomer", req.CustomerName)
		assert.Equal(t, "c@example.com", req.CustomerEmail)
		assert.Len(t, req.Ref, 8)
		require.Len(t, req.ReferenceImages, 1)
		assert.Equal(t, "image/png", req.ReferenceImages[0].ContentType)
		assert.Contains(t, d.files.files, req.ReferenceImages[0].FileKey)
		assert.Equal(t, []string{"customrequest.submitted"}, eventNames(d.events.Events()))
	})

	t.Run("rejects a bad request", func(t *testing.T) {
		d := newDeps(t)
		in := &customrequest.RequestInput{Category: "SPACESHIPS", Description: "too short", DesiredDate: time.Now().Add(-time.Hour)}
		_, err := d.svc.SubmitRequest(t.Context(), customer, in, nil)
		var verr *formmap.ValidationError
		require.ErrorAs(t, err, &verr)
		assert.Contains(t, verr.Errors, "Category")
		assert.Contains(t, verr.Errors, "Description")
		assert.Contains(t, verr.Errors, "DesiredDate")
	})

	t.Run("rejects non images and cleans up", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customer, customer.ID).Return(&client.Client{ID: clientID}, nil)

		_, err := d.svc.SubmitRequest(t.Context(), customer, validInput(), []io.Reader{
			bytes.NewReader(pngBytes), strings.NewReader("<html>not an image</html>"),
		})
		assert.ErrorIs(t, err, customrequest.ErrInvalidImage)
		assert.Empty(t, d.files.files, "saved images are removed")
	})

	t.Run("too many images", func(t *testing.T) {
		d := newDeps(t)
		imgs := make([]io.Reader, customrequest.MaxImages+1)
		_, err := d.svc.SubmitRequest(t.Context(), customer, validInput(), imgs)
		assert.ErrorIs(t, err, customrequest.ErrTooManyImages)
	})
}

func TestGetMyRequestByRef(t *testing.T) {
	t.Run("others' requests are not found", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(requested(), nil)
		_, err := d.svc.GetMyRequestByRef(t.Context(), stranger, "ab12-cd34")
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	})

	t.Run("an expired quote is saved as expired", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(quoted(-time.Minute), nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.MatchedBy(func(r *customrequest.CustomRequest) bool {
			return r.Status == customrequest.StatusExpired
		}), mock.Anything).RunAndReturn(returnUpdated)

		req, err := d.svc.GetMyRequestByRef(t.Context(), customer, ref)
		require.NoError(t, err)
		assert.Equal(t, customrequest.StatusExpired, req.Status)
	})
}

func TestSendQuote(t *testing.T) {
	validQuote := func() *customrequest.QuoteInput {
		return &customrequest.QuoteInput{Price: 1200, DepositPercent: 60, LeadTimeDays: 10, ValidUntil: time.Now().Add(72 * time.Hour)}
	}

	t.Run("staff only", func(t *testing.T) {
		d := newDeps(t)
		_, err := d.svc.SendQuote(t.Context(), customer, reqID, validQuote())
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("quotes a request", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByID(mock.Anything, reqID).Return(requested(), nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)

		req, err := d.svc.SendQuote(t.Context(), admin, reqID, validQuote())
		require.NoError(t, err)
		assert.Equal(t, customrequest.StatusQuoted, req.Status)
		require.NotNil(t, req.Quote)
		assert.Equal(t, 1200.0, req.Quote.Price)
		assert.Equal(t, 720.0, req.Quote.DepositAmount())
		assert.Equal(t, "a1", req.Quote.QuotedBy)
		assert.Equal(t, "Ad Min", req.Quote.QuotedByName)
		assert.Equal(t, []string{"customrequest.quoted"}, eventNames(d.events.Events()))
	})

	t.Run("requotes an expired quote", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByID(mock.Anything, reqID).Return(quoted(-time.Minute), nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)

		req, err := d.svc.SendQuote(t.Context(), admin, reqID, validQuote())
		require.NoError(t, err)
		assert.Equal(t, customrequest.StatusQuoted, req.Status)
	})

	t.Run("deposit at least the minimum, valid in the future", func(t *testing.T) {
		d := newDeps(t)
		q := validQuote()
		q.DepositPercent = 20
		q.ValidUntil = time.Now().Add(-time.Hour)
		_, err := d.svc.SendQuote(t.Context(), admin, reqID, q)
		var verr *formmap.ValidationError
		require.ErrorAs(t, err, &verr)
		assert.Contains(t, verr.Errors, "DepositPercent")
		assert.Contains(t, verr.Errors, "ValidUntil")
	})

	t.Run("not once accepted", func(t *testing.T) {
		d := newDeps(t)
		r := quoted(time.Hour)
		r.Status = customrequest.StatusAccepted
		d.repo.EXPECT().GetRequestByID(mock.Anything, reqID).Return(r, nil)
		_, err := d.svc.SendQuote(t.Context(), admin, reqID, validQuote())
		assert.ErrorIs(t, err, customrequest.ErrClosed)
	})
}

func TestAcceptQuote(t *testing.T) {
	checkout := &order.CheckoutInput{ShippingMethod: shipping.Pickup}

	t.Run("places the order", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(quoted(time.Hour), nil)
		d.orders.EXPECT().PlaceCustomOrder(mock.Anything, customer, mock.MatchedBy(func(in *order.CustomOrderInput) bool {
			return in.Checkout.Token == "custom-request:"+reqID &&
				in.Checkout.ShippingMethod == shipping.Pickup &&
				in.Price == 1200 && in.DepositPercent == 50 && in.LeadTimeDays == 10 &&
				in.RequestRef == ref && in.Name == "Custom Wallets"
		})).Return(&order.Order{ID: "o1", Ref: "ORDREF01"}, nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)

		req, ord, err := d.svc.AcceptQuote(t.Context(), customer, ref, checkout)
		require.NoError(t, err)
		assert.Equal(t, "o1", ord.ID)
		assert.Equal(t, customrequest.StatusAccepted, req.Status)
		assert.Equal(t, "ORDREF01", req.OrderRef)
		assert.False(t, req.AcceptedAt.IsZero())
		assert.Equal(t, []string{"customrequest.accepted"}, eventNames(d.events.Events()))
	})

	t.Run("a failed accept fails the order with it", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(quoted(time.Hour), nil)
		d.orders.EXPECT().PlaceCustomOrder(mock.Anything, customer, mock.Anything).Return(&order.Order{ID: "o1"}, nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).Return(nil, customrequest.ErrConflict)

		_, _, err := d.svc.AcceptQuote(t.Context(), customer, ref, checkout)
		assert.ErrorIs(t, err, customrequest.ErrConflict)
		assert.Equal(t, 1, d.tx.Calls(), "the order is placed in the accept's transaction")
		assert.Empty(t, d.events.Events())
	})

	t.Run("expired quote", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(quoted(-time.Minute), nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)
		_, _, err := d.svc.AcceptQuote(t.Context(), customer, ref, checkout)
		assert.ErrorIs(t, err, customrequest.ErrQuoteExpired)
	})

	t.Run("nothing to accept yet", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(requested(), nil)
		_, _, err := d.svc.AcceptQuote(t.Context(), customer, ref, checkout)
		assert.ErrorIs(t, err, customrequest.ErrClosed)
	})

	t.Run("not someone else's", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(quoted(time.Hour), nil)
		_, _, err := d.svc.AcceptQuote(t.Context(), stranger, ref, checkout)
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	})
}

func TestWithdrawAndDecline(t *testing.T) {
	t.Run("declining a quote", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(quoted(time.Hour), nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)

		req, err := d.svc.WithdrawMyRequest(t.Context(), customer, ref, " too pricey ")
		require.NoError(t, err)
		assert.Equal(t, customrequest.StatusDeclined, req.Status)
		assert.Equal(t, customrequest.ClosedByCustomer, req.ClosedBy)
		assert.Equal(t, "too pricey", req.CloseNote)
		assert.Equal(t, []string{"customrequest.closed"}, eventNames(d.events.Events()))
	})

	t.Run("canceling before a quote", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(requested(), nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)

		req, err := d.svc.WithdrawMyRequest(t.Context(), customer, ref, "")
		require.NoError(t, err)
		assert.Equal(t, customrequest.StatusCanceled, req.Status)
	})

	t.Run("not once accepted", func(t *testing.T) {
		d := newDeps(t)
		r := quoted(time.Hour)
		r.Status = customrequest.StatusAccepted
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(r, nil)
		_, err := d.svc.WithdrawMyRequest(t.Context(), customer, ref, "")
		assert.ErrorIs(t, err, customrequest.ErrClosed)
	})

	t.Run("staff decline", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByID(mock.Anything, reqID).Return(requested(), nil)
		d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)

		req, err := d.svc.DeclineRequest(t.Context(), admin, reqID, "We don't work with that leather")
		require.NoError(t, err)
		assert.Equal(t, customrequest.StatusDeclined, req.Status)
		assert.Equal(t, customrequest.ClosedByStaff, req.ClosedBy)

		_, err = d.svc.DeclineRequest(t.Context(), customer, reqID, "")
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})
}

func TestMessages(t *testing.T) {
	t.Run("customer message", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(requested(), nil)
		d.repo.EXPECT().AddRequestMessage(mock.Anything, reqID, mock.MatchedBy(func(m customrequest.Message) bool {
			return !m.FromStaff && m.Body == "Any update?" && m.AuthorID == customer.ID && m.ID != ""
		})).Return(requested(), nil)

		_, err := d.svc.PostMyMessage(t.Context(), customer, ref, "  Any update?  ")
		require.NoError(t, err)
		require.Len(t, d.events.Events(), 1)
		ev := d.events.Events()[0].(customrequest.MessagePosted)
		assert.False(t, ev.Message.FromStaff)
	})

	t.Run("staff message", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByID(mock.Anything, reqID).Return(requested(), nil)
		d.repo.EXPECT().AddRequestMessage(mock.Anything, reqID, mock.MatchedBy(func(m customrequest.Message) bool { return m.FromStaff })).
			Return(requested(), nil)
		_, err := d.svc.PostStaffMessage(t.Context(), admin, reqID, "Sketch attached soon")
		require.NoError(t, err)
	})

	t.Run("empty or closed", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(requested(), nil).Once()
		_, err := d.svc.PostMyMessage(t.Context(), customer, ref, "   ")
		assert.ErrorIs(t, err, customrequest.ErrEmptyMessage)

		r := requested()
		r.Status = customrequest.StatusCanceled
		d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(r, nil).Once()
		_, err = d.svc.PostMyMessage(t.Context(), customer, ref, "hello")
		assert.ErrorIs(t, err, customrequest.ErrClosed)
	})
}

func TestGetRequestsStatusFilter(t *testing.T) {
	d := newDeps(t)
	live, stale := quoted(time.Hour), quoted(-time.Minute)
	stale.ID = "01J00000000000000000000013"
	d.repo.EXPECT().GetRequests(mock.Anything, customrequest.StatusQuoted).Return([]customrequest.CustomRequest{*live, *stale}, nil)
	d.repo.EXPECT().UpdateRequest(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(returnUpdated)

	reqs, err := d.svc.GetRequests(t.Context(), admin, customrequest.StatusQuoted)
	require.NoError(t, err)
	require.Len(t, reqs, 1, "quotes that ran out aren't quoted anymore")
	assert.Equal(t, reqID, reqs[0].ID)

	_, err = d.svc.GetRequests(t.Context(), customer, "")
	assert.ErrorIs(t, err, errs.ErrForbidden)
}

func TestReferenceImages(t *testing.T) {
	d := newDeps(t)
	r := requested()
	r.ReferenceImages = []customrequest.Attachment{{ID: "img1", FileKey: "requests/x/img1.png", ContentType: "image/png"}}
	d.files.files["requests/x/img1.png"] = pngBytes
	d.repo.EXPECT().GetRequestByRef(mock.Anything, ref).Return(r, nil)

	f, att, err := d.svc.OpenMyImage(t.Context(), customer, ref, "img1")
	require.NoError(t, err)
	defer f.Close()
	assert.Equal(t, "image/png", att.ContentType)

	_, _, err = d.svc.OpenMyImage(t.Context(), stranger, ref, "img1")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	_, _, err = d.svc.OpenImage(t.Context(), customer, reqID, "img1")
	assert.ErrorIs(t, err, errs.ErrForbidden)
}
