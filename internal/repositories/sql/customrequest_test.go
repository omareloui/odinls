package sql

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/customrequest"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

func (tr *testRepo) request(userID, clientID string, mods ...func(*customrequest.CustomRequest)) *customrequest.CustomRequest {
	tr.t.Helper()
	r := &customrequest.CustomRequest{
		Ref: uniqueName("CR"), UserID: userID, ClientID: clientID,
		Category: product.Wallets, Description: "A long wallet with a coin pocket", Status: customrequest.StatusRequested,
	}
	for _, m := range mods {
		m(r)
	}
	got, err := tr.CreateRequest(tr.ctx, r)
	require.NoError(tr.t, err)
	return got
}

func TestCustomRequests(t *testing.T) {
	tr := newTestRepo(t)
	u := tr.user()
	c := tr.client(func(c *client.Client) { c.UserID = u.ID })
	desired := time.Now().Add(30 * 24 * time.Hour)

	r := tr.request(u.ID, c.ID, func(r *customrequest.CustomRequest) {
		r.Budget = "1500"
		r.DesiredDate = desired
		r.ReferenceImages = []customrequest.Attachment{
			{ID: ids.New(), FileKey: "requests/x/1.png", ContentType: "image/png"},
			{ID: ids.New(), FileKey: "requests/x/2.png", ContentType: "image/png"},
		}
		r.Messages = []customrequest.Message{{ID: ids.New(), AuthorID: u.ID, AuthorName: "Ada", Body: "hello", CreatedAt: time.Now()}}
	})
	assert.True(t, ids.Valid(r.ID))
	assert.Equal(t, sqldb.Norm(desired), r.DesiredDate)
	assert.Nil(t, r.Quote)
	require.Len(t, r.ReferenceImages, 2)
	assert.Equal(t, "requests/x/2.png", r.ReferenceImages[1].FileKey)
	require.Len(t, r.Messages, 1)

	byRef, err := tr.GetRequestByRef(tr.ctx, r.Ref)
	require.NoError(t, err)
	assert.Equal(t, r.ID, byRef.ID)

	// Quote it.
	prev := r.UpdatedAt
	r.Status = customrequest.StatusQuoted
	r.Quote = &customrequest.Quote{
		Price: 1200, DepositPercent: 50, LeadTimeDays: 14, Note: "veg-tan",
		ValidUntil: time.Now().Add(7 * 24 * time.Hour), QuotedBy: ids.New(), QuotedByName: "Staff", QuotedAt: time.Now(),
	}
	quoted, err := tr.UpdateRequest(tr.ctx, r, prev)
	require.NoError(t, err)
	assert.Equal(t, customrequest.StatusQuoted, quoted.Status)
	require.NotNil(t, quoted.Quote)
	assert.Equal(t, 1200.0, quoted.Quote.Price)
	assert.Equal(t, 14, quoted.Quote.LeadTimeDays)
	assert.Equal(t, "Staff", quoted.Quote.QuotedByName)
	assert.Equal(t, sqldb.Norm(r.Quote.ValidUntil), quoted.Quote.ValidUntil)
	assert.Len(t, quoted.ReferenceImages, 2)
	assert.True(t, quoted.UpdatedAt.After(prev) || quoted.UpdatedAt.Equal(prev))

	// A save based on a stale read conflicts.
	stale := *quoted
	stale.Status = customrequest.StatusDeclined
	_, err = tr.UpdateRequest(tr.ctx, &stale, prev)
	assert.ErrorIs(t, err, customrequest.ErrConflict)

	// Posting a message bumps updated_at, so a save from before it
	// conflicts too.
	withMsg, err := tr.AddRequestMessage(tr.ctx, r.ID, customrequest.Message{
		ID: ids.New(), AuthorID: ids.New(), AuthorName: "Staff", FromStaff: true, Body: "Any color?", CreatedAt: time.Now(),
	})
	require.NoError(t, err)
	require.Len(t, withMsg.Messages, 2)
	assert.True(t, withMsg.Messages[1].FromStaff)
	_, err = tr.UpdateRequest(tr.ctx, &stale, quoted.UpdatedAt)
	assert.ErrorIs(t, err, customrequest.ErrConflict)

	// Accept: link the order.
	o := tr.order(c.ID)
	withMsg.Status = customrequest.StatusAccepted
	withMsg.OrderID, withMsg.OrderRef, withMsg.AcceptedAt = o.ID, o.Ref, time.Now()
	accepted, err := tr.UpdateRequest(tr.ctx, withMsg, withMsg.UpdatedAt)
	require.NoError(t, err)
	assert.Equal(t, o.ID, accepted.OrderID)
	assert.Len(t, accepted.Messages, 2, "the thread survives a save")

	// Lists.
	other := tr.request(u.ID, c.ID)
	all, err := tr.GetRequests(tr.ctx, "")
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, other.ID, all[0].ID, "newest first")
	acc, err := tr.GetRequests(tr.ctx, customrequest.StatusAccepted)
	require.NoError(t, err)
	require.Len(t, acc, 1)
	assert.Equal(t, r.ID, acc[0].ID)
	mine, err := tr.GetRequestsByUserID(tr.ctx, u.ID)
	require.NoError(t, err)
	assert.Len(t, mine, 2)
	none, err := tr.GetRequestsByUserID(tr.ctx, tr.user().ID)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestCustomRequestErrors(t *testing.T) {
	tr := newTestRepo(t)
	u := tr.user()
	c := tr.client()
	r := tr.request(u.ID, c.ID)

	_, err := tr.CreateRequest(tr.ctx, &customrequest.CustomRequest{Ref: r.Ref, UserID: u.ID, ClientID: c.ID, Category: product.Wallets, Description: "d", Status: customrequest.StatusRequested})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "refs are unique")
	_, err = tr.CreateRequest(tr.ctx, &customrequest.CustomRequest{Ref: "X1", UserID: ids.New(), ClientID: c.ID, Category: product.Wallets, Description: "d", Status: customrequest.StatusRequested})
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown user")

	ghost := *r
	ghost.ID = ids.New()
	_, err = tr.UpdateRequest(tr.ctx, &ghost, r.UpdatedAt)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound, "missing, not a conflict")
	_, err = tr.AddRequestMessage(tr.ctx, ids.New(), customrequest.Message{Body: "x"})
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.GetRequestByID(tr.ctx, "bad")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	_, err = tr.GetRequestByRef(tr.ctx, "nope")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}
