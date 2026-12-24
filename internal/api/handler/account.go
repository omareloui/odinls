package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/former"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

// The /account pages are for the signed-in user's own data: every handler
// acts on the claims' user (and their client), never on an ID from the
// request, besides address IDs within that client.

func (h *handler) GetAccount(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	usr, err := h.app.UserService.GetUser(r.Context(), actorFromClaims(claims), claims.ID)
	if err != nil {
		return responder.Error(err)
	}

	fd := new(views.ProfileFormData)
	h.fm.MapToForm(&user.ProfileUpdate{Name: usr.Name, Phone: usr.Phone}, nil, fd)
	return responder.OK(responder.WithComponent(views.AccountProfilePage(claims, usr.Email, usr.EmailVerified, fd)))
}

func (h *handler) EditAccount(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)

	p := new(user.ProfileUpdate)
	if err := former.Populate(r, p); err != nil {
		return responder.BadRequest()
	}

	var updated *user.User
	err := h.withinTx(ctx, func(ctx context.Context) error {
		var err error
		if updated, err = h.app.UserService.UpdateProfile(ctx, actorFromClaims(claims), claims.ID, p); err != nil {
			return err
		}
		if _, err := h.app.ClientService.SyncClientName(ctx, updated); err != nil {
			logger.FromCtx(ctx).Error("syncing the client name", zap.String("user_id", updated.ID), zap.Error(err))
		}
		return nil
	})
	if err != nil {
		fd := new(views.ProfileFormData)
		h.fm.MapToForm(p, err, fd)
		return responder.Error(err, responder.WithComponentIfValidationErr(views.ProfileForm(fd, false)))
	}
	// The name is in the access token.
	if err := h.signIn(w, updated); err != nil {
		return responder.Error(err)
	}

	fd := new(views.ProfileFormData)
	h.fm.MapToForm(&user.ProfileUpdate{Name: updated.Name, Phone: updated.Phone}, nil, fd)
	return responder.OK(responder.WithComponent(views.ProfileForm(fd, true)))
}

func (h *handler) GetAccountPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	usr, err := h.app.UserService.GetUser(r.Context(), actorFromClaims(claims), claims.ID)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.AccountPasswordPage(claims, usr.HasPassword(), new(views.PasswordFormData))))
}

func (h *handler) EditAccountPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	actor := actorFromClaims(claims)

	usr, err := h.app.UserService.GetUser(r.Context(), actor, claims.ID)
	if err != nil {
		return responder.Error(err)
	}
	hadPassword := usr.HasPassword()

	c := new(user.PasswordChange)
	if err := former.Populate(r, c); err != nil {
		return responder.BadRequest()
	}

	if _, err := h.app.UserService.ChangePassword(r.Context(), actor, claims.ID, c); err != nil {
		fd := new(views.PasswordFormData)
		h.fm.MapToForm(c, err, fd)
		// Never echo passwords back.
		fd.CurrentPassword.Value, fd.Password.Value, fd.ConfirmPassword.Value = "", "", ""
		if errors.Is(err, user.ErrWrongPassword) {
			fd.CurrentPassword.Error = "That's not your current password"
			return responder.UnprocessableEntity(responder.WithComponent(views.PasswordForm(hadPassword, fd, false)))
		}
		return responder.Error(err, responder.WithComponentIfValidationErr(views.PasswordForm(hadPassword, fd, false)))
	}

	return responder.OK(responder.WithComponent(views.PasswordForm(true, new(views.PasswordFormData), true)))
}

func (h *handler) GetAccountAddresses(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	cli, err := h.ownClient(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	form := views.AddressForm{Data: h.newAddressFormData(len(cli.Addresses) == 0)}
	return responder.OK(responder.WithComponent(views.AccountAddressesPage(claims, cli, form)))
}

func (h *handler) CreateAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	cli, err := h.ownClient(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	addr := new(client.Address)
	if err := former.Populate(r, addr); err != nil {
		return responder.BadRequest()
	}

	updated, err := h.app.ClientService.AddAddress(r.Context(), claims, cli.ID, addr)
	if err != nil {
		form := views.AddressForm{Data: new(views.AddressFormData), Open: true}
		h.fm.MapToForm(addr, err, form.Data)
		if errors.Is(err, client.ErrTooManyAddresses) {
			form.Error = "You've reached the maximum number of saved addresses."
			return responder.UnprocessableEntity(responder.WithComponent(views.NewAddressForm(form)))
		}
		return responder.Error(err, responder.WithComponentIfValidationErr(views.NewAddressForm(form)))
	}

	return h.addressBook(w, updated)
}

func (h *handler) GetEditAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	cli, err := h.ownClient(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	id := r.PathValue("id")
	addr, ok := cli.AddressByID(id)
	if !ok {
		return responder.NotFound()
	}

	fd := new(views.AddressFormData)
	h.fm.MapToForm(addr, nil, fd)
	return responder.OK(responder.WithComponent(views.EditAddressForm(id, fd)))
}

func (h *handler) EditAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	cli, err := h.ownClient(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	id := r.PathValue("id")
	addr := new(client.Address)
	if err := former.Populate(r, addr); err != nil {
		return responder.BadRequest()
	}

	updated, err := h.app.ClientService.UpdateAddress(r.Context(), claims, cli.ID, id, addr)
	if err != nil {
		fd := new(views.AddressFormData)
		h.fm.MapToForm(addr, err, fd)
		return responder.Error(err, responder.WithComponentIfValidationErr(views.EditAddressForm(id, fd)))
	}

	return h.addressBook(w, updated)
}

func (h *handler) DeleteAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	cli, err := h.ownClient(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	updated, err := h.app.ClientService.DeleteAddress(r.Context(), claims, cli.ID, r.PathValue("id"))
	if err != nil {
		return responder.Error(err)
	}
	return h.addressBook(w, updated)
}

func (h *handler) SetDefaultAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	cli, err := h.ownClient(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	updated, err := h.app.ClientService.SetDefaultAddress(r.Context(), claims, cli.ID, r.PathValue("id"))
	if err != nil {
		return responder.Error(err)
	}
	return h.addressBook(w, updated)
}

// ownClient returns the signed-in user's client, creating it if needed (e.g.
// for accounts made before clients were linked on sign-up).
func (h *handler) ownClient(ctx context.Context, claims *jwtadapter.AccessClaims) (*client.Client, error) {
	usr, err := h.app.UserService.GetUser(ctx, actorFromClaims(claims), claims.ID)
	if err != nil {
		return nil, err
	}
	return h.app.ClientService.EnsureClientForUser(ctx, usr)
}

// addressBook answers an address change with the whole address book (the
// default may have moved), whatever element the request targeted.
func (h *handler) addressBook(w http.ResponseWriter, cli *client.Client) (templ.Component, error) {
	w.Header().Set("HX-Retarget", "#address-book")
	w.Header().Set("HX-Reswap", "outerHTML")
	form := views.AddressForm{Data: h.newAddressFormData(len(cli.Addresses) == 0)}
	return responder.OK(responder.WithComponent(views.AddressBook(cli, form)))
}

// newAddressFormData is an empty address form; the first address defaults to
// being the default one.
func (h *handler) newAddressFormData(first bool) *views.AddressFormData {
	fd := new(views.AddressFormData)
	h.fm.MapToForm(&client.Address{IsDefault: first}, nil, fd)
	return fd
}
