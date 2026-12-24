package product

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

const (
	// MaxImagesPerProduct caps uploads per product.
	MaxImagesPerProduct = 20
	maxAltLen           = 255
)

var (
	ErrTooManyImages  = fmt.Errorf("%w: a product can have at most %d images", errs.ErrInvalidImage, MaxImagesPerProduct)
	ErrDuplicateImage = fmt.Errorf("%w: this image is already uploaded", errs.ErrInvalidImage)
)

// imageKey is the storage key of one rendition. Keys include the content
// hash, so a file under a key never changes and can be cached forever.
func imageKey(productID, imageID, size string) string {
	return fmt.Sprintf("products/%s/%s-%s.webp", productID, imageID, size)
}

func (s *productService) AddProductImage(ctx context.Context, claims *jwtadapter.AccessClaims, id string, r io.Reader, alt string) (*Product, error) {
	if !canWrite(claims) {
		return nil, errs.ErrForbidden
	}

	prod, err := s.repo.GetProductByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(prod.Images) >= MaxImagesPerProduct {
		return nil, ErrTooManyImages
	}

	widths := make([]int, len(ImageSizes))
	for i, size := range ImageSizes {
		widths[i] = size.Width
	}

	renditions, hash, err := s.imageProcessor.Process(r, widths)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(prod.Images, func(img Image) bool { return img.ID == hash }) {
		return nil, ErrDuplicateImage
	}

	img := Image{ID: hash, Alt: cleanAlt(alt), Sizes: map[string]string{}}
	for i, rend := range renditions {
		size := ImageSizes[i].Name
		url, err := s.storage.Save(ctx, bytes.NewReader(rend.Data), imageKey(id, hash, size))
		if err != nil {
			s.deleteImageFiles(ctx, id, hash)
			return nil, err
		}
		img.Sizes[size] = url
	}

	// The files are saved outside the transaction; read the product again
	// inside it, since it may have changed while they were.
	updated, err := interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Product, error) {
		prod, err := s.repo.GetProductByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if len(prod.Images) >= MaxImagesPerProduct {
			return nil, ErrTooManyImages
		}
		if slices.ContainsFunc(prod.Images, func(img Image) bool { return img.ID == hash }) {
			return nil, ErrDuplicateImage
		}
		img.Order = nextImageOrder(prod.Images)
		return s.repo.UpdateProductImages(ctx, id, append(prod.Images, img), nil)
	})
	if err != nil {
		// A duplicate's files are the stored image's own (same key).
		if !errors.Is(err, ErrDuplicateImage) {
			s.deleteImageFiles(context.WithoutCancel(ctx), id, hash)
		}
		return nil, err
	}
	return updated, nil
}

func (s *productService) UpdateProductImage(ctx context.Context, claims *jwtadapter.AccessClaims, id, imageID, alt string, variantIDs []string) (*Product, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Product, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		prod, err := s.repo.GetProductByID(ctx, id)
		if err != nil {
			return nil, err
		}

		idx := slices.IndexFunc(prod.Images, func(img Image) bool { return img.ID == imageID })
		if idx == -1 {
			return nil, errs.ErrDocumentNotFound
		}
		prod.Images[idx].Alt = cleanAlt(alt)

		for _, vid := range variantIDs {
			if _, ok := prod.VariantByID(vid); !ok {
				return nil, errs.ErrInvalidID
			}
		}

		members := variantImageMembers(prod)
		for i := range prod.Variants {
			vid := prod.Variants[i].ID
			if slices.Contains(variantIDs, vid) {
				members[vid] = appendUnique(members[vid], imageID)
			} else {
				members[vid] = slices.DeleteFunc(members[vid], func(m string) bool { return m == imageID })
			}
		}

		return s.repo.UpdateProductImages(ctx, id, prod.Images, syncVariantImages(prod, members))
	})
}

func (s *productService) ReorderProductImages(ctx context.Context, claims *jwtadapter.AccessClaims, id string, imageIDs []string) (*Product, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Product, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		prod, err := s.repo.GetProductByID(ctx, id)
		if err != nil {
			return nil, err
		}

		// The new order must list every image exactly once, so a stale page
		// can't drop or duplicate images.
		if len(imageIDs) != len(prod.Images) {
			return nil, errs.ErrInvalidID
		}
		imgs := make([]Image, 0, len(imageIDs))
		for i, imageID := range imageIDs {
			idx := slices.IndexFunc(prod.Images, func(img Image) bool { return img.ID == imageID })
			if idx == -1 || slices.Contains(imageIDs[:i], imageID) {
				return nil, errs.ErrInvalidID
			}
			img := prod.Images[idx]
			img.Order = i
			imgs = append(imgs, img)
		}
		prod.Images = imgs

		return s.repo.UpdateProductImages(ctx, id, imgs, syncVariantImages(prod, variantImageMembers(prod)))
	})
}

func (s *productService) DeleteProductImage(ctx context.Context, claims *jwtadapter.AccessClaims, id, imageID string) (*Product, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Product, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		prod, err := s.repo.GetProductByID(ctx, id)
		if err != nil {
			return nil, err
		}

		if !slices.ContainsFunc(prod.Images, func(img Image) bool { return img.ID == imageID }) {
			return nil, errs.ErrDocumentNotFound
		}
		prod.Images = slices.DeleteFunc(prod.Images, func(img Image) bool { return img.ID == imageID })

		members := variantImageMembers(prod)
		for vid := range members {
			members[vid] = slices.DeleteFunc(members[vid], func(m string) bool { return m == imageID })
		}

		updated, err := s.repo.UpdateProductImages(ctx, id, prod.Images, syncVariantImages(prod, members))
		if err != nil {
			return nil, err
		}

		// Only once the delete is saved: a rollback keeps the image.
		s.tx.AfterCommit(ctx, func(ctx context.Context) {
			s.deleteImageFiles(context.WithoutCancel(ctx), id, imageID)
		})
		return updated, nil
	})
}

// deleteImageFiles removes every rendition of an image. Failures are only
// logged: an orphaned file is harmless, a failed request isn't.
func (s *productService) deleteImageFiles(ctx context.Context, productID, imageID string) {
	for _, size := range ImageSizes {
		if err := s.storage.Delete(ctx, imageKey(productID, imageID, size.Name)); err != nil {
			logger.FromCtx(ctx).Warn("deleting an image file",
				zap.String("product", productID), zap.String("image", imageID), zap.Error(err))
		}
	}
}

// variantImageMembers maps each variant id to the ids of the images assigned
// to it.
func variantImageMembers(prod *Product) map[string][]string {
	members := make(map[string][]string, len(prod.Variants))
	for _, v := range prod.Variants {
		ids := make([]string, 0, len(v.Images))
		for _, img := range v.Images {
			ids = append(ids, img.ID)
		}
		members[v.ID] = ids
	}
	return members
}

// syncVariantImages rebuilds each variant's images from the product's, so
// the copies share their alt text and order. Ids missing from the product's
// images are dropped.
func syncVariantImages(prod *Product, members map[string][]string) map[string][]Image {
	out := make(map[string][]Image, len(members))
	for vid, ids := range members {
		imgs := []Image{}
		for _, img := range sortedImages(prod.Images) {
			if slices.Contains(ids, img.ID) {
				imgs = append(imgs, img)
			}
		}
		out[vid] = imgs
	}
	return out
}

func nextImageOrder(imgs []Image) int {
	next := 0
	for _, img := range imgs {
		next = max(next, img.Order+1)
	}
	return next
}

func cleanAlt(alt string) string {
	alt = strings.Join(strings.Fields(alt), " ")
	if len(alt) > maxAltLen {
		alt = strings.ToValidUTF8(alt[:maxAltLen], "")
	}
	return alt
}

func appendUnique(s []string, v string) []string {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}

// IsImageError reports whether err is a user-facing image upload error.
func IsImageError(err error) bool {
	return errors.Is(err, errs.ErrInvalidImage) || errors.Is(err, errs.ErrFileTooLarge)
}
