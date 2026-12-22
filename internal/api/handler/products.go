package handler

import (
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/former"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

func (h *handler) GetProducts(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)

	claims := getClaims(ctx)

	l.Debug("getting the products...", zap.Any("claims", claims))
	prods, err := h.app.ProductService.GetProducts(claims)
	if err != nil {
		l.Error("getting the products", zap.Error(err), zap.Any("claims", claims))
		return responder.Error(err)
	}

	materials, err := h.app.MaterialService.GetMaterials(claims)
	if err != nil {
		l.Error("getting the materials", zap.Error(err), zap.Any("claims", claims))
		return responder.Error(err)
	}

	l.Debug("rendering the products page...")
	comp := views.ProductsPage(claims, prods, materials)
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) CreateProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)

	l := logger.FromCtx(ctx)

	prod := new(product.Product)
	err := former.Populate(r, prod)
	if err != nil {
		l.Error("populating the product", zap.Error(err))
		return responder.BadRequest()
	}

	l.Debug("populated the product", zap.Any("product", prod))

	createdProd, err := h.app.ProductService.CreateProduct(claims, prod)
	if err != nil {
		l.Error("creating the product", zap.Any("product", prod), zap.Error(err))
		materials, matErr := h.app.MaterialService.GetMaterials(claims)
		if matErr != nil {
			return responder.Error(matErr)
		}

		fd := new(views.ProductFormData)
		h.fm.MapToForm(prod, err, fd)
		comp := views.CreateProductForm(prod, fd, materials, claims.Craftsman.HourlyRate)
		return responder.Error(err, responder.WithComponentIfValidationErr(comp))
	}

	materials, err := h.app.MaterialService.GetMaterials(claims)
	if err != nil {
		return responder.Error(err)
	}

	oobComp := views.ProductOOB(createdProd, claims.Craftsman.HourlyRate)
	comp := views.CreateProductForm(&product.Product{},
		&views.ProductFormData{Variants: []views.ProductVariantFormData{{}}},
		materials,
		claims.Craftsman.HourlyRate)
	return responder.OK(responder.WithOOBComponent(w, ctx, oobComp),
		responder.WithComponent(comp))
}

func (h *handler) GetProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	prod, err := h.app.ProductService.GetProductByID(claims, id)
	if err != nil {
		return responder.Error(err)
	}
	comp := views.Product(prod, claims.Craftsman.HourlyRate)
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) GetEditProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	prod, err := h.app.ProductService.GetProductByID(claims, id)
	if err != nil {
		return responder.Error(err)
	}

	materials, err := h.app.MaterialService.GetMaterials(claims)
	if err != nil {
		return responder.Error(err)
	}

	fd := new(views.ProductFormData)
	h.fm.MapToForm(prod, nil, fd)
	comp := views.EditProduct(prod, fd, materials, claims.Craftsman.HourlyRate)
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) EditProduct(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	prod := new(product.Product)
	err := former.Populate(r, prod)
	if err != nil {
		return responder.BadRequest()
	}

	prod, err = h.app.ProductService.UpdateProductByID(claims, id, prod)
	if err != nil {
		materials, matErr := h.app.MaterialService.GetMaterials(claims)
		if matErr != nil {
			return responder.Error(matErr)
		}

		fd := new(views.ProductFormData)
		h.fm.MapToForm(prod, err, fd)
		comp := views.EditProduct(prod, fd, materials, claims.Craftsman.HourlyRate)
		return responder.Error(err, responder.WithComponentIfValidationErr(comp))
	}

	return responder.OK(responder.WithComponent(views.Product(prod, claims.Craftsman.HourlyRate)))
}
