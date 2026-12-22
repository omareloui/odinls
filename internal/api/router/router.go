package router

import (
	"fmt"
	"io/fs"
	"net/http"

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

	mux.Handle("GET /{$}", handlePub(h.GetHomepage))
	mux.Handle("GET /dashboard", handleStaff(h.GetDashboardHome))

	mux.Handle("GET /login", handlePub(h.GetLogin))
	mux.Handle("POST /login", handlePub(h.Login))
	mux.Handle("GET /register", handlePub(h.GetRegister))
	mux.Handle("POST /register", handlePub(h.Register))
	mux.Handle("POST /logout", handle(h.Logout))
	mux.Handle("GET /refresh-tokens", handlePub(h.RefreshTokens))

	mux.Handle("GET /dashboard/users", handleStaff(h.GetUsers))
	mux.Handle("GET /dashboard/users/{id}", handleStaff(h.GetUser))
	mux.Handle("GET /dashboard/users/{id}/edit", handleStaff(h.GetEditUser))
	mux.Handle("PUT /dashboard/users/{id}", handleStaff(h.EditUser))
	mux.Handle("PATCH /dashboard/users/{id}/unset-craftsman", handleStaff(h.UnsetCraftsman))
	mux.Handle("GET /dashboard/users/craftsman-form", handleStaff(h.GetCraftsmanForm))

	mux.Handle("GET /dashboard/clients", handleStaff(h.GetClients))
	mux.Handle("GET /dashboard/clients/{id}", handleStaff(h.GetClient))
	mux.Handle("GET /dashboard/clients/{id}/edit", handleStaff(h.GetEditClient))
	mux.Handle("PUT /dashboard/clients/{id}", handleStaff(h.EditClient))
	mux.Handle("POST /dashboard/clients", handleStaff(h.CreateClient))

	mux.Handle("GET /dashboard/materials", handleStaff(h.GetMaterials))
	mux.Handle("GET /dashboard/materials/{id}", handleStaff(h.GetMaterial))
	mux.Handle("GET /dashboard/materials/{id}/edit", handleStaff(h.GetEditMaterial))
	mux.Handle("PUT /dashboard/materials/{id}", handleStaff(h.EditMaterial))
	mux.Handle("POST /dashboard/materials", handleStaff(h.CreateMaterial))

	mux.Handle("GET /dashboard/suppliers", handleStaff(h.GetSuppliers))
	mux.Handle("GET /dashboard/suppliers/{id}", handleStaff(h.GetSupplier))
	mux.Handle("GET /dashboard/suppliers/{id}/edit", handleStaff(h.GetEditSupplier))
	mux.Handle("PUT /dashboard/suppliers/{id}", handleStaff(h.EditSupplier))
	mux.Handle("POST /dashboard/suppliers", handleStaff(h.CreateSupplier))

	mux.Handle("GET /dashboard/products", handleStaff(h.GetProducts))
	mux.Handle("GET /dashboard/products/{id}", handleStaff(h.GetProduct))
	mux.Handle("GET /dashboard/products/{id}/edit", handleStaff(h.GetEditProduct))
	mux.Handle("PUT /dashboard/products/{id}", handleStaff(h.EditProduct))
	mux.Handle("POST /dashboard/products", handleStaff(h.CreateProduct))
	mux.Handle("GET /dashboard/products/{id}/images", handleStaff(h.GetProductImages))
	mux.Handle("POST /dashboard/products/{id}/images", handleStaff(h.AddProductImage))
	mux.Handle("PUT /dashboard/products/{id}/images/{imageID}", handleStaff(h.UpdateProductImage))
	mux.Handle("PUT /dashboard/products/{id}/images/order", handleStaff(h.ReorderProductImages))
	mux.Handle("DELETE /dashboard/products/{id}/images/{imageID}", handleStaff(h.DeleteProductImage))

	mux.Handle("GET /dashboard/orders", handleStaff(h.GetOrders))
	mux.Handle("GET /dashboard/orders/{id}", handleStaff(h.GetOrder))
	mux.Handle("GET /dashboard/orders/{id}/edit", handleStaff(h.GetEditOrder))
	mux.Handle("PUT /dashboard/orders/{id}", handleStaff(h.EditOrder))
	mux.Handle("POST /dashboard/orders", handleStaff(h.CreateOrder))

	mux.Handle("GET /unauthorized", handlePub(h.Unauthorized))

	// TODO(storefront): drop these after one release. /products is left out on
	// purpose: it becomes the public catalog.
	for _, p := range []string{"users", "clients", "materials", "suppliers", "orders"} {
		mux.Handle("GET /"+p, movedToDashboard())
		mux.Handle("GET /"+p+"/{rest...}", movedToDashboard())
	}

	static(mux, []string{"styles", "js", "images"}, "./web/public")
	uploads(mux, uploadDir)
	mux.Handle("/", handlePub(h.NotFound))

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

// handleStaff is handle restricted to staff members (see middleware.Staff).
func handleStaff(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	appendMiddlewares = append(appendMiddlewares, middleware.Staff)
	return handlePub(h, appendMiddlewares...)
}

func handle(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	appendMiddlewares = append(appendMiddlewares, middleware.Protected)
	return handlePub(h, appendMiddlewares...)
}

func handlePub(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	var handler http.Handler = process(h)

	for i := len(appendMiddlewares) - 1; i >= 0; i-- {
		handler = appendMiddlewares[i](handler)
	}

	handler = middleware.Auth(handler)
	handler = middleware.Recoverer(handler)
	handler = middleware.RequestLogger(handler)
	handler = middleware.CorrelationID(handler)

	return handler
}
