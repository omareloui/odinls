package handler

import (
	"encoding/xml"
	"fmt"
	"net/http"

	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

const sitemapPageSize = 100

type sitemapURL struct {
	Loc string `xml:"loc"`
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

func (h *handler) Sitemap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	st := settings.FromContext(ctx)

	paths := []string{"/", "/products", "/about", views.CarePath, views.CustomRequestPath}

	categories, err := h.app.ProductService.GetPublishedCategories(ctx, nil)
	if err != nil {
		l.Error("sitemap: getting categories", zap.Error(err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	for _, c := range categories {
		paths = append(paths, views.ShopQuery{Category: c.Category}.URL())
	}

	for page := 1; ; page++ {
		prods, total, err := h.app.ProductService.GetPublishedProducts(ctx, nil, product.CatalogFilter{}, product.Page{Number: page, Size: sitemapPageSize})
		if err != nil {
			l.Error("sitemap: getting products", zap.Error(err))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		for _, p := range prods {
			paths = append(paths, views.ProductPath(p.Slug))
		}
		if len(prods) == 0 || page*sitemapPageSize >= total {
			break
		}
	}

	set := sitemapURLSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, p := range paths {
		set.URLs = append(set.URLs, sitemapURL{Loc: st.AbsURL(p)})
	}

	out, err := xml.Marshal(set)
	if err != nil {
		l.Error("sitemap: encoding", zap.Error(err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
}

func (h *handler) Robots(w http.ResponseWriter, r *http.Request) {
	st := settings.FromContext(r.Context())
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	fmt.Fprintf(w, "User-agent: *\nDisallow: %s\nDisallow: /login\nDisallow: /register\nDisallow: /refresh-tokens\n\nSitemap: %s\n",
		views.DashboardRoot, st.AbsURL("/sitemap.xml"))
}
