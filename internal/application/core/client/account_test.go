package client_test

import (
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/client"
	client_mock "github.com/omareloui/odinls/internal/application/core/client/mocks"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	userID   = "665dbe5ac352603c7e73fa03"
	otherID  = "665dbe5ac352603c7e73fa04"
	clientID = "665dbe5ac352603c7e73fb01"
)

var (
	customer  = &jwtadapter.AccessClaims{ID: userID, Role: user.NoAuthority}
	stranger  = &jwtadapter.AccessClaims{ID: otherID, Role: user.NoAuthority}
	craftsman = &jwtadapter.AccessClaims{ID: otherID, Role: user.NoAuthority, Craftsman: &user.Craftsman{}}
)

func newSvc(t *testing.T) (*client_mock.MockClientRepository, client.ClientService) {
	repo := client_mock.NewMockClientRepository(t)
	v := formmap.NewValidator()
	_ = v.RegisterValidation("not_blank", func(validator.FieldLevel) bool { return true })
	return repo, client.NewClientService(repo, v, conformadaptor.NewSanitizer())
}

func newUser() *user.User {
	return &user.User{ID: userID, Name: user.Name{First: "Jane", Last: "Doe"}, Username: "jane", Email: "jane@example.com"}
}

func echoCreate(c *client.Client) (*client.Client, error) {
	cp := *c
	cp.ID = clientID
	return &cp, nil
}

func TestEnsureClientForUser(t *testing.T) {
	t.Run("returns the linked client", func(t *testing.T) {
		repo, svc := newSvc(t)
		linked := &client.Client{ID: clientID, UserID: userID}
		repo.EXPECT().GetClientByUserID(userID).Return(linked, nil)
		got, err := svc.EnsureClientForUser(newUser())
		require.NoError(t, err)
		assert.Same(t, linked, got)
	})

	t.Run("doesn't link by an unverified email", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByUserID(userID).Return(nil, errs.ErrDocumentNotFound)
		repo.EXPECT().CreateClient(mock.Anything).RunAndReturn(echoCreate)
		got, err := svc.EnsureClientForUser(newUser())
		require.NoError(t, err)
		assert.Equal(t, userID, got.UserID)
		assert.Equal(t, "Jane Doe", got.Name)
		assert.Equal(t, "jane@example.com", got.ContactInfo.Emails["account"])
	})

	t.Run("links a staff-created client by verified email", func(t *testing.T) {
		repo, svc := newSvc(t)
		usr := newUser()
		usr.EmailVerified = true
		repo.EXPECT().GetClientByUserID(userID).Return(nil, errs.ErrDocumentNotFound)
		repo.EXPECT().GetUnlinkedClientByEmail("jane@example.com").Return(&client.Client{ID: clientID}, nil)
		repo.EXPECT().LinkClientToUser(clientID, userID).Return(&client.Client{ID: clientID, UserID: userID}, nil)
		_, err := svc.EnsureClientForUser(usr)
		assert.NoError(t, err)
	})

	t.Run("disambiguates a taken name with the username", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByUserID(userID).Return(nil, errs.ErrDocumentNotFound)
		repo.EXPECT().CreateClient(mock.MatchedBy(func(c *client.Client) bool { return c.Name == "Jane Doe" })).
			Return(nil, errs.ErrDocumentAlreadyExists).Once()
		repo.EXPECT().CreateClient(mock.Anything).RunAndReturn(echoCreate).Once()
		got, err := svc.EnsureClientForUser(newUser())
		require.NoError(t, err)
		assert.Equal(t, "Jane Doe (jane)", got.Name)
	})
}

func addr(id string, def bool) client.Address {
	return client.Address{
		ID: id, Governorate: shipping.Cairo, City: "Nasr City", Street: "1 St.",
		Phone: "01001234567", IsDefault: def,
	}
}

func owned(addrs ...client.Address) *client.Client {
	return &client.Client{ID: clientID, UserID: userID, Name: "Jane Doe", Addresses: addrs}
}

func defaults(addrs []client.Address) []string {
	var ids []string
	for _, a := range addrs {
		if a.IsDefault {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

func echoAddresses(_ string, addrs []client.Address) (*client.Client, error) {
	return owned(addrs...), nil
}

func TestAddresses(t *testing.T) {
	t.Run("strangers can't touch another customer's addresses", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", true)), nil)
		_, err := svc.DeleteAddress(stranger, clientID, "a")
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("customers can't touch unlinked clients", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(&client.Client{ID: clientID}, nil)
		_, err := svc.AddAddress(&jwtadapter.AccessClaims{ID: "", Role: user.NoAuthority}, clientID, &client.Address{})
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("staff writers can", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", true), addr("b", false)), nil)
		repo.EXPECT().SetClientAddresses(clientID, mock.Anything).RunAndReturn(echoAddresses)
		_, err := svc.SetDefaultAddress(craftsman, clientID, "b")
		assert.NoError(t, err)
	})

	t.Run("the first address becomes the default", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(), nil)
		repo.EXPECT().SetClientAddresses(clientID, mock.Anything).RunAndReturn(echoAddresses)
		in := addr("", false)
		in.Governorate = "cairo"
		got, err := svc.AddAddress(customer, clientID, &in)
		require.NoError(t, err)
		require.Len(t, got.Addresses, 1)
		assert.True(t, got.Addresses[0].IsDefault)
		assert.NotEmpty(t, got.Addresses[0].ID)
		assert.Equal(t, shipping.Cairo, got.Addresses[0].Governorate)
	})

	t.Run("a new default address takes over", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", true)), nil)
		repo.EXPECT().SetClientAddresses(clientID, mock.Anything).RunAndReturn(echoAddresses)
		in := addr("", true)
		got, err := svc.AddAddress(customer, clientID, &in)
		require.NoError(t, err)
		assert.Equal(t, []string{got.Addresses[1].ID}, defaults(got.Addresses))
	})

	t.Run("rejects an unknown governorate", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(), nil)
		in := addr("", false)
		in.Governorate = "ATLANTIS"
		_, err := svc.AddAddress(customer, clientID, &in)
		var verr *formmap.ValidationError
		require.ErrorAs(t, err, &verr)
		assert.True(t, verr.HasError("Governorate"))
	})

	t.Run("unsetting the default moves it to another address", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", true), addr("b", false)), nil)
		repo.EXPECT().SetClientAddresses(clientID, mock.Anything).RunAndReturn(echoAddresses)
		in := addr("", false)
		got, err := svc.UpdateAddress(customer, clientID, "a", &in)
		require.NoError(t, err)
		assert.Equal(t, []string{"b"}, defaults(got.Addresses))
	})

	t.Run("the only address stays the default", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", true)), nil)
		repo.EXPECT().SetClientAddresses(clientID, mock.Anything).RunAndReturn(echoAddresses)
		in := addr("", false)
		got, err := svc.UpdateAddress(customer, clientID, "a", &in)
		require.NoError(t, err)
		assert.Equal(t, []string{"a"}, defaults(got.Addresses))
	})

	t.Run("deleting the default promotes the first remaining one", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", false), addr("b", true), addr("c", false)), nil)
		repo.EXPECT().SetClientAddresses(clientID, mock.Anything).RunAndReturn(echoAddresses)
		got, err := svc.DeleteAddress(customer, clientID, "b")
		require.NoError(t, err)
		assert.Equal(t, []string{"a"}, defaults(got.Addresses))
	})

	t.Run("set default", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", true), addr("b", false)), nil)
		repo.EXPECT().SetClientAddresses(clientID, mock.Anything).RunAndReturn(echoAddresses)
		got, err := svc.SetDefaultAddress(customer, clientID, "b")
		require.NoError(t, err)
		assert.Equal(t, []string{"b"}, defaults(got.Addresses))
	})

	t.Run("unknown address", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetClientByID(clientID).Return(owned(addr("a", true)), nil)
		_, err := svc.DeleteAddress(customer, clientID, "zzz")
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	})
}
