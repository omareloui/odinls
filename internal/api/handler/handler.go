package handler

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/formmap"
	application "github.com/omareloui/odinls/internal/application/core"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/interfaces"
)

type HandlerMethod func(w http.ResponseWriter, r *http.Request) (templ.Component, error)

type Handler interface {
	GetLanding(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetShop(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetShopProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAbout(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetCare(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetDashboardHome(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetLogin(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	Login(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetRegister(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	Register(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	Logout(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	RefreshTokens(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	VerifyEmail(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	ResendVerification(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetForgotPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	ForgotPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetResetPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	ResetPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GoogleSignIn(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GoogleCallback(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetAccount(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditAccount(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAccountPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditAccountPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAccountAddresses(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CreateAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetEditAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	DeleteAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	SetDefaultAccountAddress(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAccountOrders(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAccountOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	AddAccountOrderProof(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CancelAccountOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	PayAccountOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAccountPayment(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetCustomRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	SubmitCustomRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAccountRequests(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetAccountRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	AcceptAccountRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	WithdrawAccountRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	PostAccountRequestMessage(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetCart(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetCartCount(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	AddCartItem(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	UpdateCartItem(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	RemoveCartItem(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetCheckout(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	PlaceOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetUsers(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetUser(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetEditUser(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditUser(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	UnsetCraftsman(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetCraftsmanForm(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetClients(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CreateClient(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetClient(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetEditClient(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditClient(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetSuppliers(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CreateSupplier(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetSupplier(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetEditSupplier(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditSupplier(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetProducts(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CreateProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetEditProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetProductImages(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	AddProductImage(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	UpdateProductImage(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	ReorderProductImages(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	DeleteProductImage(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetOrders(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CreateOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetEditOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	ConfirmOrderDeposit(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	RejectOrderDeposit(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditOrderDeposit(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CancelOrderByStaff(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	RecordOrderRefund(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	RefundOrderOnline(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditOrderMaterials(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetOrderItemsEditor(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditOrderItemProgress(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditOrderItemCraftsman(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetMyWork(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetRequests(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	QuoteRequest(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	DeclineRequestByStaff(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	PostRequestMessage(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetShippingZones(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditShippingZone(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetMaterials(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	CreateMaterial(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetMaterial(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	GetEditMaterial(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditMaterial(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	GetSettings(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	EditSettings(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	Unauthorized(w http.ResponseWriter, r *http.Request) (templ.Component, error)
	NotFound(w http.ResponseWriter, r *http.Request) (templ.Component, error)

	// Plain http handlers, for responses that aren't HTML pages.

	Sitemap(w http.ResponseWriter, r *http.Request)
	Robots(w http.ResponseWriter, r *http.Request)
	// GetAccountOrderProof and GetOrderProof stream a private payment proof
	// (to its owner and to staff).
	GetAccountOrderProof(w http.ResponseWriter, r *http.Request)
	GetOrderProof(w http.ResponseWriter, r *http.Request)
	// GetAccountRequestImage and GetRequestImage stream a private custom
	// request reference image (to its owner and to staff).
	GetAccountRequestImage(w http.ResponseWriter, r *http.Request)
	GetRequestImage(w http.ResponseWriter, r *http.Request)
	// PaymentWebhook takes the payment providers' webhooks (public; the
	// provider's signature is checked).
	PaymentWebhook(w http.ResponseWriter, r *http.Request)

	// StoreContext is a middleware that puts the store settings in the
	// request context, for the storefront layout and SEO tags.
	StoreContext(next http.Handler) http.Handler
}

// Config holds handler settings that come from the environment.
type Config struct {
	// UploadMaxBytes caps the size of one uploaded file.
	UploadMaxBytes int64
	// Google signs users in with Google; nil turns it off.
	Google OAuthProvider
	// SecureCookies marks cookies Secure (the site is served over HTTPS).
	SecureCookies bool
}

// OAuthProvider is an OAuth/OpenID Connect sign-in provider (authorization
// code flow with PKCE).
type OAuthProvider interface {
	// NewVerifier returns a new PKCE code verifier.
	NewVerifier() string
	// AuthCodeURL is the provider's consent page URL.
	AuthCodeURL(state, verifier string) string
	// Identify exchanges the callback's code and returns who signed in.
	Identify(ctx context.Context, code, verifier string) (*user.OAuthIdentity, error)
}

type handler struct {
	app *application.Application
	fm  interfaces.FormMapper
	cfg Config
}

func New(app *application.Application, cfg Config) Handler {
	mapper := formmap.NewMapper()
	// Date inputs use "yyyy-mm-dd".
	mapper.RegisterConverter(reflect.TypeOf(time.Time{}), func(v reflect.Value) string {
		t := v.Interface().(time.Time)
		if t.IsZero() {
			return ""
		}
		return t.Format(time.DateOnly)
	})
	// Lists edited in a textarea (e.g. personalization options) are one
	// item per line.
	mapper.RegisterConverter(reflect.TypeOf([]string{}), func(v reflect.Value) string {
		return strings.Join(v.Interface().([]string), "\n")
	})
	return &handler{app: app, fm: mapper, cfg: cfg}
}

// withinTx runs fn in one transaction, for a write that takes several
// service calls (the services join it).
func (h *handler) withinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return interfaces.OrNoTx(h.app.Tx).WithinTx(ctx, fn)
}
