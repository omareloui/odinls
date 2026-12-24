package router

import (
	"fmt"
	"io/fs"
	"net/http"

	"github.com/omareloui/odinls/config"
	"github.com/omareloui/odinls/internal/api/handler"
	"github.com/omareloui/odinls/internal/api/middleware"
	"github.com/omareloui/odinls/web/views"
)

type Router interface {
	http.Handler
}

// UploadsPrefix is the URL path uploaded files are served under.
const UploadsPrefix = "/uploads"

func New(h handler.Handler, uploadDir string) Router {
	mux := http.NewServeMux()
	rt := routes{store: h.StoreContext}

	mux.Handle("GET /{$}", rt.pub(h.GetLanding))
	mux.Handle("GET /products", rt.pub(h.GetShop))
	mux.Handle("GET /products/{slug}", rt.pub(h.GetShopProduct))
	mux.Handle("GET /about", rt.pub(h.GetAbout))
	mux.Handle("GET "+views.CarePath, rt.pub(h.GetCare))
	mux.Handle("GET /sitemap.xml", rt.plain(h.Sitemap))
	mux.Handle("GET /robots.txt", rt.plain(h.Robots))

	mux.Handle("GET /dashboard", rt.staff(h.GetDashboardHome))
	mux.Handle("GET /dashboard/settings", rt.staff(h.GetSettings))
	mux.Handle("PUT /dashboard/settings", rt.staff(h.EditSettings))

	mux.Handle("GET /login", rt.pub(h.GetLogin))
	mux.Handle("POST /login", rt.pub(h.Login))
	mux.Handle("GET /register", rt.pub(h.GetRegister))
	mux.Handle("POST /register", rt.pub(h.Register))
	mux.Handle("POST /logout", rt.protected(h.Logout))
	mux.Handle("GET /refresh-tokens", rt.pub(h.RefreshTokens))
	mux.Handle("GET "+views.VerifyEmailPath, rt.pub(h.VerifyEmail))
	mux.Handle("GET "+views.ForgotPasswordPath, rt.pub(h.GetForgotPassword))
	mux.Handle("POST "+views.ForgotPasswordPath, rt.pub(h.ForgotPassword))
	mux.Handle("GET "+views.ResetPasswordPath, rt.pub(h.GetResetPassword))
	mux.Handle("POST "+views.ResetPasswordPath, rt.pub(h.ResetPassword))
	mux.Handle("GET /auth/google", rt.pub(h.GoogleSignIn))
	mux.Handle("GET "+config.GoogleOAuthCallbackPath, rt.pub(h.GoogleCallback))

	mux.Handle("GET /account", rt.protected(h.GetAccount))
	mux.Handle("PUT /account", rt.protected(h.EditAccount))
	mux.Handle("GET /account/password", rt.protected(h.GetAccountPassword))
	mux.Handle("PUT /account/password", rt.protected(h.EditAccountPassword))
	mux.Handle("POST /account/verify-email", rt.protected(h.ResendVerification))
	mux.Handle("GET /account/addresses", rt.protected(h.GetAccountAddresses))
	mux.Handle("POST /account/addresses", rt.protected(h.CreateAccountAddress))
	mux.Handle("GET /account/addresses/{id}/edit", rt.protected(h.GetEditAccountAddress))
	mux.Handle("PUT /account/addresses/{id}", rt.protected(h.EditAccountAddress))
	mux.Handle("DELETE /account/addresses/{id}", rt.protected(h.DeleteAccountAddress))
	mux.Handle("PATCH /account/addresses/{id}/default", rt.protected(h.SetDefaultAccountAddress))
	mux.Handle("GET /account/orders", rt.protected(h.GetAccountOrders))
	mux.Handle("GET /account/orders/{ref}", rt.protected(h.GetAccountOrder))
	mux.Handle("POST /account/orders/{ref}/proofs", rt.protected(h.AddAccountOrderProof))
	mux.Handle("POST /account/orders/{ref}/cancel", rt.protected(h.CancelAccountOrder))
	mux.Handle("POST /account/orders/{ref}/pay", rt.protected(h.PayAccountOrder))
	mux.Handle("GET /account/orders/{ref}/payments/{paymentID}", rt.protected(h.GetAccountPayment))
	mux.Handle("POST /webhooks/{provider}", rt.plain(h.PaymentWebhook))
	mux.Handle("GET /account/orders/{ref}/proofs/{proofID}", rt.file(h.GetAccountOrderProof, middleware.Protected))

	mux.Handle("GET "+views.CustomRequestPath, rt.pub(h.GetCustomRequest))
	mux.Handle("POST "+views.CustomRequestPath, rt.protected(h.SubmitCustomRequest))
	mux.Handle("GET /account/requests", rt.protected(h.GetAccountRequests))
	mux.Handle("GET /account/requests/{ref}", rt.protected(h.GetAccountRequest))
	mux.Handle("POST /account/requests/{ref}/accept", rt.protected(h.AcceptAccountRequest))
	mux.Handle("POST /account/requests/{ref}/withdraw", rt.protected(h.WithdrawAccountRequest))
	mux.Handle("POST /account/requests/{ref}/messages", rt.protected(h.PostAccountRequestMessage))
	mux.Handle("GET /account/requests/{ref}/images/{imageID}", rt.file(h.GetAccountRequestImage, middleware.Protected))

	mux.Handle("GET /cart", rt.protected(h.GetCart))
	mux.Handle("GET /cart/count", rt.pub(h.GetCartCount))
	mux.Handle("POST /cart/items", rt.protected(h.AddCartItem))
	mux.Handle("PUT /cart/items/{key}", rt.protected(h.UpdateCartItem))
	mux.Handle("DELETE /cart/items/{key}", rt.protected(h.RemoveCartItem))
	mux.Handle("GET /checkout", rt.protected(h.GetCheckout))
	mux.Handle("POST /checkout", rt.protected(h.PlaceOrder))

	mux.Handle("GET /dashboard/users", rt.staff(h.GetUsers))
	mux.Handle("GET /dashboard/users/{id}", rt.staff(h.GetUser))
	mux.Handle("GET /dashboard/users/{id}/edit", rt.staff(h.GetEditUser))
	mux.Handle("PUT /dashboard/users/{id}", rt.staff(h.EditUser))
	mux.Handle("PATCH /dashboard/users/{id}/unset-craftsman", rt.staff(h.UnsetCraftsman))
	mux.Handle("GET /dashboard/users/craftsman-form", rt.staff(h.GetCraftsmanForm))

	mux.Handle("GET /dashboard/clients", rt.staff(h.GetClients))
	mux.Handle("GET /dashboard/clients/{id}", rt.staff(h.GetClient))
	mux.Handle("GET /dashboard/clients/{id}/edit", rt.staff(h.GetEditClient))
	mux.Handle("PUT /dashboard/clients/{id}", rt.staff(h.EditClient))
	mux.Handle("POST /dashboard/clients", rt.staff(h.CreateClient))

	mux.Handle("GET /dashboard/materials", rt.staff(h.GetMaterials))
	mux.Handle("GET /dashboard/materials/{id}", rt.staff(h.GetMaterial))
	mux.Handle("GET /dashboard/materials/{id}/edit", rt.staff(h.GetEditMaterial))
	mux.Handle("PUT /dashboard/materials/{id}", rt.staff(h.EditMaterial))
	mux.Handle("POST /dashboard/materials", rt.staff(h.CreateMaterial))

	mux.Handle("GET /dashboard/suppliers", rt.staff(h.GetSuppliers))
	mux.Handle("GET /dashboard/suppliers/{id}", rt.staff(h.GetSupplier))
	mux.Handle("GET /dashboard/suppliers/{id}/edit", rt.staff(h.GetEditSupplier))
	mux.Handle("PUT /dashboard/suppliers/{id}", rt.staff(h.EditSupplier))
	mux.Handle("POST /dashboard/suppliers", rt.staff(h.CreateSupplier))

	mux.Handle("GET /dashboard/products", rt.staff(h.GetProducts))
	mux.Handle("GET /dashboard/products/{id}", rt.staff(h.GetProduct))
	mux.Handle("GET /dashboard/products/{id}/edit", rt.staff(h.GetEditProduct))
	mux.Handle("PUT /dashboard/products/{id}", rt.staff(h.EditProduct))
	mux.Handle("POST /dashboard/products", rt.staff(h.CreateProduct))
	mux.Handle("GET /dashboard/products/{id}/images", rt.staff(h.GetProductImages))
	mux.Handle("POST /dashboard/products/{id}/images", rt.staff(h.AddProductImage))
	mux.Handle("PUT /dashboard/products/{id}/images/{imageID}", rt.staff(h.UpdateProductImage))
	mux.Handle("PUT /dashboard/products/{id}/images/order", rt.staff(h.ReorderProductImages))
	mux.Handle("DELETE /dashboard/products/{id}/images/{imageID}", rt.staff(h.DeleteProductImage))

	mux.Handle("GET /dashboard/orders", rt.staff(h.GetOrders))
	mux.Handle("GET /dashboard/orders/{id}", rt.staff(h.GetOrder))
	mux.Handle("GET /dashboard/orders/{id}/edit", rt.staff(h.GetEditOrder))
	mux.Handle("PUT /dashboard/orders/{id}", rt.staff(h.EditOrder))
	mux.Handle("POST /dashboard/orders", rt.staff(h.CreateOrder))
	mux.Handle("POST /dashboard/orders/{id}/deposit/confirm", rt.staff(h.ConfirmOrderDeposit))
	mux.Handle("POST /dashboard/orders/{id}/deposit/reject", rt.staff(h.RejectOrderDeposit))
	mux.Handle("PUT /dashboard/orders/{id}/deposit", rt.staff(h.EditOrderDeposit))
	mux.Handle("GET /dashboard/orders/{id}/proofs/{proofID}", rt.file(h.GetOrderProof, middleware.Staff))
	mux.Handle("POST /dashboard/orders/{id}/cancel", rt.staff(h.CancelOrderByStaff))
	mux.Handle("POST /dashboard/orders/{id}/refunds", rt.staff(h.RecordOrderRefund))
	mux.Handle("POST /dashboard/orders/{id}/refunds/online", rt.staff(h.RefundOrderOnline))
	mux.Handle("PUT /dashboard/orders/{id}/materials", rt.staff(h.EditOrderMaterials))
	mux.Handle("GET /dashboard/orders/{id}/items", rt.staff(h.GetOrderItemsEditor))
	mux.Handle("PUT /dashboard/orders/{id}/items/{itemID}/progress", rt.staff(h.EditOrderItemProgress))
	mux.Handle("PUT /dashboard/orders/{id}/items/{itemID}/craftsman", rt.staff(h.EditOrderItemCraftsman))
	mux.Handle("GET /dashboard/my-work", rt.staff(h.GetMyWork))

	mux.Handle("GET /dashboard/requests", rt.staff(h.GetRequests))
	mux.Handle("GET /dashboard/requests/{id}", rt.staff(h.GetRequest))
	mux.Handle("POST /dashboard/requests/{id}/quote", rt.staff(h.QuoteRequest))
	mux.Handle("POST /dashboard/requests/{id}/decline", rt.staff(h.DeclineRequestByStaff))
	mux.Handle("POST /dashboard/requests/{id}/messages", rt.staff(h.PostRequestMessage))
	mux.Handle("GET /dashboard/requests/{id}/images/{imageID}", rt.file(h.GetRequestImage, middleware.Staff))

	mux.Handle("GET /dashboard/shipping", rt.staff(h.GetShippingZones))
	mux.Handle("PUT /dashboard/shipping/{governorate}", rt.staff(h.EditShippingZone))

	mux.Handle("GET /unauthorized", rt.pub(h.Unauthorized))

	// TODO(storefront): drop these after one release. /products is left out on
	// purpose: it's the public catalog.
	for _, p := range []string{"users", "clients", "materials", "suppliers", "orders"} {
		mux.Handle("GET /"+p, movedToDashboard())
		mux.Handle("GET /"+p+"/{rest...}", movedToDashboard())
	}

	static(mux, []string{"styles", "js", "images"}, "./web/public")
	uploads(mux, uploadDir)
	mux.Handle("/", rt.pub(h.NotFound))

	return middleware.Recoverer(mux)
}

func static(mux *http.ServeMux, paths []string, fspath string) {
	fs := http.StripPrefix("/", http.FileServer(http.Dir(fspath)))
	for _, prefix := range paths {
		mux.Handle(fmt.Sprintf("GET /%s/{path...}", prefix), middleware.CorrelationID(middleware.RequestLogger(middleware.Recoverer(fs))))
	}
}

// uploads serves uploaded files. Their keys are content-hashed, so a URL's
// content never changes and can be cached for good.
func uploads(mux *http.ServeMux, dir string) {
	files := http.StripPrefix(UploadsPrefix+"/", http.FileServer(noDirListing{http.Dir(dir)}))
	immutable := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		files.ServeHTTP(w, r)
	})
	mux.Handle("GET "+UploadsPrefix+"/{path...}", middleware.CorrelationID(middleware.RequestLogger(middleware.Recoverer(immutable))))
}

// noDirListing hides directories, so /uploads/ paths can't be browsed.
type noDirListing struct {
	fs http.FileSystem
}

func (n noDirListing) Open(name string) (http.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}

// movedToDashboard permanently redirects an old staff path to its /dashboard
// equivalent, keeping the query string.
func movedToDashboard() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := views.DashboardRoot + r.URL.Path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	})
}

// routes wraps handlers with the shared middleware chain.
type routes struct {
	// store puts the store settings in the request context.
	store func(http.Handler) http.Handler
}

// staff is protected, restricted to staff members (see middleware.Staff).
func (rt routes) staff(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	appendMiddlewares = append(appendMiddlewares, middleware.Staff)
	return rt.pub(h, appendMiddlewares...)
}

// protected requires a signed-in user.
func (rt routes) protected(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	appendMiddlewares = append(appendMiddlewares, middleware.Protected)
	return rt.pub(h, appendMiddlewares...)
}

// pub is a public page.
func (rt routes) pub(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	var handler http.Handler = process(h)

	for i := len(appendMiddlewares) - 1; i >= 0; i-- {
		handler = appendMiddlewares[i](handler)
	}

	handler = middleware.Auth(handler)
	// Before Auth, so the pages its middlewares render get the settings too.
	handler = rt.store(handler)
	handler = middleware.Recoverer(handler)
	handler = middleware.RequestLogger(handler)
	handler = middleware.CorrelationID(handler)

	return handler
}

// file is a non-page response (e.g. a private file) behind auth middlewares
// such as middleware.Protected or middleware.Staff.
func (rt routes) file(h http.HandlerFunc, guards ...func(http.Handler) http.Handler) http.Handler {
	var handler http.Handler = h
	for i := len(guards) - 1; i >= 0; i-- {
		handler = guards[i](handler)
	}
	handler = middleware.Auth(handler)
	handler = rt.store(handler)
	return middleware.CorrelationID(middleware.RequestLogger(middleware.Recoverer(handler)))
}

// plain is a public, non-page response (sitemap, robots.txt).
func (rt routes) plain(h http.HandlerFunc) http.Handler {
	return middleware.CorrelationID(middleware.RequestLogger(middleware.Recoverer(rt.store(h))))
}
