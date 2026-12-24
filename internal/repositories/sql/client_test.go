package sql

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
)

func address(label string, def bool) client.Address {
	return client.Address{
		ID: ids.New(), Label: label, Governorate: shipping.Alexandria,
		City: "Alexandria", Street: "Corniche", Phone: "01001234567", IsDefault: def,
	}
}

func TestClientCRUD(t *testing.T) {
	tr := newTestRepo(t)

	contacts := client.ContactInfo{
		PhoneNumbers: map[string]string{"mobile": "01001234567", "home": "034000000"},
		Emails:       map[string]string{"work": "ada@example.com"},
		Links:        map[string]string{"site": "https://example.com"},
	}
	c := tr.client(func(c *client.Client) {
		c.Notes = "VIP"
		c.WholesaleAsDefault = true
		c.ContactInfo = contacts
		c.Addresses = []client.Address{address("Home", true), address("Work", false)}
	})
	assert.True(t, ids.Valid(c.ID))
	assert.Empty(t, c.UserID)
	assert.Equal(t, "VIP", c.Notes)
	assert.True(t, c.WholesaleAsDefault)
	assert.Equal(t, contacts, c.ContactInfo)
	require.Len(t, c.Addresses, 2)
	assert.Equal(t, "Home", c.Addresses[0].Label)
	assert.True(t, c.Addresses[0].IsDefault)

	// A whole-client update replaces the contacts and keeps the addresses.
	upd := *c
	upd.Name = "Renamed"
	upd.Notes = ""
	upd.ContactInfo = client.ContactInfo{Emails: map[string]string{"main": "new@example.com"}}
	upd.Addresses = nil
	got, err := tr.UpdateClientByID(tr.ctx, c.ID, &upd)
	require.NoError(t, err)
	assert.Equal(t, "Renamed", got.Name)
	assert.Empty(t, got.Notes)
	assert.Equal(t, upd.ContactInfo, got.ContactInfo)
	assert.Len(t, got.Addresses, 2)
	assert.Equal(t, c.CreatedAt, got.CreatedAt)

	got, err = tr.SetClientAddresses(tr.ctx, c.ID, []client.Address{address("Only", true)})
	require.NoError(t, err)
	require.Len(t, got.Addresses, 1)
	assert.Equal(t, "Only", got.Addresses[0].Label)

	got, err = tr.SetClientAddresses(tr.ctx, c.ID, nil)
	require.NoError(t, err)
	assert.Empty(t, got.Addresses)

	got, err = tr.UpdateClientName(tr.ctx, c.ID, "Ada L")
	require.NoError(t, err)
	assert.Equal(t, "Ada L", got.Name)

	all, err := tr.GetClients(tr.ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestClientUserLink(t *testing.T) {
	tr := newTestRepo(t)
	u := tr.user()

	unlinked := tr.client(func(c *client.Client) {
		c.ContactInfo.Emails = map[string]string{"main": "ada@example.com"}
	})
	tr.client(func(c *client.Client) { c.ContactInfo.Emails = map[string]string{"main": "other@example.com"} })

	got, err := tr.GetUnlinkedClientByEmail(tr.ctx, "ada@example.com")
	require.NoError(t, err)
	assert.Equal(t, unlinked.ID, got.ID)

	_, err = tr.GetClientByUserID(tr.ctx, u.ID)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	got, err = tr.LinkClientToUser(tr.ctx, unlinked.ID, u.ID)
	require.NoError(t, err)
	assert.Equal(t, u.ID, got.UserID)

	got, err = tr.GetClientByUserID(tr.ctx, u.ID)
	require.NoError(t, err)
	assert.Equal(t, unlinked.ID, got.ID)

	_, err = tr.GetUnlinkedClientByEmail(tr.ctx, "ada@example.com")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound, "linked clients don't match")

	// A staff update without a user keeps the link.
	upd := *got
	upd.UserID = ""
	got, err = tr.UpdateClientByID(tr.ctx, got.ID, &upd)
	require.NoError(t, err)
	assert.Equal(t, u.ID, got.UserID)

	// One client per user.
	_, err = tr.CreateClient(tr.ctx, &client.Client{Name: "Second", UserID: u.ID})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
	other := tr.client()
	_, err = tr.LinkClientToUser(tr.ctx, other.ID, u.ID)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)

	_, err = tr.LinkClientToUser(tr.ctx, other.ID, ids.New())
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown user")
}

func TestClientErrors(t *testing.T) {
	tr := newTestRepo(t)
	c := tr.client()

	_, err := tr.CreateClient(tr.ctx, &client.Client{Name: c.Name})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "names are unique")

	_, err = tr.GetClientByID(tr.ctx, "bad")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	_, err = tr.GetClientByID(tr.ctx, ids.New())
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.UpdateClientByID(tr.ctx, ids.New(), c)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.SetClientAddresses(tr.ctx, ids.New(), nil)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	_, err = tr.SetClientAddresses(tr.ctx, c.ID, []client.Address{address("A", true), address("B", true)})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "one default address")
	got, err := tr.GetClientByID(tr.ctx, c.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Addresses, "the failed save is rolled back")
}
