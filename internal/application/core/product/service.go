package product

import (
	"io"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
)

type ProductService interface {
	GetProducts(claims *jwtadapter.AccessClaims, opts ...RetrieveOptsFunc) ([]Product, error)
	GetProductByID(claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Product, error)
	GetProductByVariantID(claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Product, error)
	CreateProduct(claims *jwtadapter.AccessClaims, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	UpdateProductByID(claims *jwtadapter.AccessClaims, id string, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)

	// AddProductImage processes the image in r into its sizes, stores them
	// and appends the image to the product.
	AddProductImage(claims *jwtadapter.AccessClaims, id string, r io.Reader, alt string) (*Product, error)
	// UpdateProductImage sets an image's alt text and the variants it's
	// assigned to (variantIDs replaces the current assignment).
	UpdateProductImage(claims *jwtadapter.AccessClaims, id, imageID, alt string, variantIDs []string) (*Product, error)
	// ReorderProductImages sets the image order; imageIDs must list every
	// product image exactly once.
	ReorderProductImages(claims *jwtadapter.AccessClaims, id string, imageIDs []string) (*Product, error)
	// DeleteProductImage removes an image from the product, its variants and
	// the storage.
	DeleteProductImage(claims *jwtadapter.AccessClaims, id, imageID string) (*Product, error)
}
