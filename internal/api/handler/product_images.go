package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

// maxImagesPerUpload caps the files in one upload request.
const maxImagesPerUpload = 10

func (h *handler) GetProductImages(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	prod, err := h.app.ProductService.GetProductByID(r.Context(), claims, r.PathValue("id"))
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.ProductImages(prod, true, "")))
}

func (h *handler) AddProductImage(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	claims := getClaims(ctx)
	id := r.PathValue("id")

	max := h.cfg.UploadMaxBytes
	r.Body = http.MaxBytesReader(w, r.Body, max*maxImagesPerUpload+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return h.productImagesResponse(ctx, claims, id, errs.ErrFileTooLarge)
		}
		return responder.BadRequest()
	}
	defer r.MultipartForm.RemoveAll()

	files := r.MultipartForm.File["images"]
	if len(files) == 0 {
		return h.productImagesResponse(ctx, claims, id, fmt.Errorf("%w: no file selected", errs.ErrInvalidImage))
	}
	if len(files) > maxImagesPerUpload {
		return h.productImagesResponse(ctx, claims, id, fmt.Errorf("%w: too many files", errs.ErrInvalidImage))
	}
	alt := r.MultipartForm.Value["alt"]

	// Stops at the first failure; the files before it stay uploaded.
	for _, fh := range files {
		if fh.Size > max {
			return h.productImagesResponse(ctx, claims, id, errs.ErrFileTooLarge)
		}
		f, err := fh.Open()
		if err != nil {
			return responder.Error(err)
		}
		_, err = h.app.ProductService.AddProductImage(ctx, claims, id, f, firstOrEmpty(alt))
		f.Close()
		if err != nil {
			l.Warn("adding a product image", zap.String("product", id), zap.String("file", fh.Filename), zap.Error(err))
			return h.productImagesResponse(ctx, claims, id, err)
		}
	}

	return h.productImagesResponse(ctx, claims, id, nil)
}

func (h *handler) UpdateProductImage(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	id := r.PathValue("id")

	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}

	_, err := h.app.ProductService.UpdateProductImage(r.Context(), claims, id, r.PathValue("imageID"), r.PostForm.Get("alt"), r.PostForm["variant"])
	return h.productImagesResponse(r.Context(), claims, id, err)
}

func (h *handler) ReorderProductImages(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	id := r.PathValue("id")

	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}

	_, err := h.app.ProductService.ReorderProductImages(r.Context(), claims, id, r.PostForm["image"])
	if errors.Is(err, errs.ErrInvalidID) {
		// The page is out of date (e.g. edited in another tab): re-render it
		// with the stored order.
		return h.productImagesResponse(r.Context(), claims, id, nil)
	}
	return h.productImagesResponse(r.Context(), claims, id, err)
}

func (h *handler) DeleteProductImage(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	id := r.PathValue("id")

	_, err := h.app.ProductService.DeleteProductImage(r.Context(), claims, id, r.PathValue("imageID"))
	return h.productImagesResponse(r.Context(), claims, id, err)
}

// productImagesResponse re-renders the product's image manager, showing
// actionErr's message when it's a user-facing image error.
func (h *handler) productImagesResponse(ctx context.Context, claims *jwtadapter.AccessClaims, id string, actionErr error) (templ.Component, error) {
	if actionErr != nil && !product.IsImageError(actionErr) {
		return responder.Error(actionErr)
	}

	prod, err := h.app.ProductService.GetProductByID(ctx, claims, id)
	if err != nil {
		return responder.Error(err)
	}

	if actionErr == nil {
		return responder.OK(responder.WithComponent(views.ProductImages(prod, true, "")))
	}

	comp := views.ProductImages(prod, true, h.imageErrMessage(actionErr))
	return responder.Error(actionErr,
		responder.WithComponentIfErrIs(errs.ErrInvalidImage, comp),
		responder.WithComponentIfErrIs(errs.ErrFileTooLarge, comp))
}

func (h *handler) imageErrMessage(err error) string {
	switch {
	case errors.Is(err, errs.ErrFileTooLarge):
		return fmt.Sprintf("Each photo must be at most %d MB.", h.cfg.UploadMaxBytes>>20)
	case errors.Is(err, product.ErrTooManyImages):
		return fmt.Sprintf("A product can have at most %d images.", product.MaxImagesPerProduct)
	case errors.Is(err, product.ErrDuplicateImage):
		return "That photo is already uploaded."
	default:
		return fmt.Sprintf("Only JPEG, PNG and WebP photos are supported (up to %d per upload).", maxImagesPerUpload)
	}
}

func firstOrEmpty(vals []string) string {
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}
