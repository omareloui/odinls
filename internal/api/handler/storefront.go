package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

const (
	shopPageSize     = 24
	landingFeatured  = 8
	maxShopPageQuery = 1000
)

func (h *handler) GetLanding(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)
	l := logger.FromCtx(ctx)

	featured, err := h.app.ProductService.GetFeaturedProducts(ctx, claims, landingFeatured)
	if err != nil {
		l.Error("getting featured products", zap.Error(err))
		return responder.Error(err)
	}

	categories, err := h.app.ProductService.GetPublishedCategories(ctx, claims)
	if err != nil {
		l.Error("getting published categories", zap.Error(err))
		return responder.Error(err)
	}

	return responder.OK(responder.WithComponent(views.LandingPage(claims, featured, categories)))
}

func (h *handler) GetShop(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)
	l := logger.FromCtx(ctx)

	q, ok := parseShopQuery(r)
	if !ok {
		return responder.NotFound()
	}

	prods, total, err := h.app.ProductService.GetPublishedProducts(ctx, claims,
		product.CatalogFilter{Category: q.Category, Query: q.Query},
		product.Page{Number: q.Page, Size: shopPageSize})
	if err != nil {
		l.Error("getting the catalog", zap.Error(err))
		return responder.Error(err)
	}

	categories, err := h.app.ProductService.GetPublishedCategories(ctx, claims)
	if err != nil {
		l.Error("getting published categories", zap.Error(err))
		return responder.Error(err)
	}

	return responder.OK(responder.WithComponent(views.ShopPage(claims, q, prods, total, shopPageSize, categories)))
}

// parseShopQuery reads the catalog query; ok is false for an unknown
// category.
func parseShopQuery(r *http.Request) (views.ShopQuery, bool) {
	v := r.URL.Query()
	q := views.ShopQuery{
		Category: product.CategoryEnum(strings.ToUpper(strings.TrimSpace(v.Get("category")))),
		Query:    strings.TrimSpace(v.Get("q")),
		Page:     1,
	}
	if q.Category != "" && q.Category.View() == "" {
		return q, false
	}
	if p, err := strconv.Atoi(v.Get("page")); err == nil && p > 1 {
		q.Page = min(p, maxShopPageQuery)
	}
	return q, true
}

func (h *handler) GetShopProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)

	prod, redirect, err := h.app.ProductService.GetPublishedProductBySlug(ctx, claims, r.PathValue("slug"))
	if err != nil {
		return responder.Error(err)
	}

	if redirect != "" {
		target := views.ProductPath(redirect)
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		return responder.MovedPermanently(w, responder.WithPath(target))
	}

	variant := prod.DefaultVariant()
	if v, ok := prod.VariantByID(r.URL.Query().Get("variant")); ok {
		variant = v
	}

	return responder.OK(responder.WithComponent(views.ShopProductPage(claims, prod, variant)))
}

func (h *handler) GetAbout(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	return responder.OK(responder.WithComponent(views.AboutPage(getClaims(r.Context()))))
}
