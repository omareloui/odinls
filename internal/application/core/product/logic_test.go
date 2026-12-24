package product_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	client_mock "github.com/omareloui/odinls/internal/application/core/client/mocks"
	counter_mock "github.com/omareloui/odinls/internal/application/core/counter/mocks"
	"github.com/omareloui/odinls/internal/application/core/product"
	product_mock "github.com/omareloui/odinls/internal/application/core/product/mocks"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/interfaces/txtest"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	prodID   = "01J00000000000000000000002"
	variantA = "01J00000000000000000000018"
	variantB = "01J00000000000000000000019"
)

var (
	adminClaims     = &jwtadapter.AccessClaims{ID: "a", Role: user.Admin}
	moderatorClaims = &jwtadapter.AccessClaims{ID: "m", Role: user.Moderator}
	customerClaims  = &jwtadapter.AccessClaims{ID: "u", Role: user.NoAuthority}
)

// fakeStorage records saved and deleted keys.
type fakeStorage struct {
	saved   []string
	deleted []string
	failOn  string
}

func (f *fakeStorage) Save(_ context.Context, r io.Reader, key string) (string, error) {
	if f.failOn != "" && strings.Contains(key, f.failOn) {
		return "", assert.AnError
	}
	f.saved = append(f.saved, key)
	return "/uploads/" + key, nil
}

func (f *fakeStorage) Delete(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return nil
}

// fakeProcessor hashes to the input text, rejecting "bad".
type fakeProcessor struct{}

func (fakeProcessor) Process(r io.Reader, widths []int) ([]interfaces.ImageRendition, string, error) {
	b, _ := io.ReadAll(r)
	if string(b) == "bad" {
		return nil, "", errs.ErrInvalidImage
	}
	out := make([]interfaces.ImageRendition, len(widths))
	for i, w := range widths {
		out[i] = interfaces.ImageRendition{Width: w, Data: b, Ext: "webp"}
	}
	return out, string(b), nil
}

type deps struct {
	repo    *product_mock.MockProductRepository
	counter *counter_mock.MockCounterService
	storage *fakeStorage
	clients *client_mock.MockClientService
	tx      *txtest.Tx
	svc     product.ProductService
}

func newDeps(t *testing.T) *deps {
	d := &deps{
		repo:    product_mock.NewMockProductRepository(t),
		counter: counter_mock.NewMockCounterService(t),
		storage: &fakeStorage{},
		clients: client_mock.NewMockClientService(t),
		tx:      &txtest.Tx{},
	}
	d.svc = product.NewProductService(d.repo, d.tx, formmap.NewValidator(), conformadaptor.NewSanitizer(), d.counter, d.storage, fakeProcessor{}, d.clients)
	return d
}

func newInput() *product.Product {
	return &product.Product{
		Name:     "minimal wallet",
		Category: product.Bags,
		Variants: []product.Variant{
			{ID: variantA, Name: "Black", Suffix: "blk", Price: 300, TimeToCraft: 2 * time.Hour},
		},
	}
}

func img(id string, order int) product.Image {
	return product.Image{ID: id, Order: order, Sizes: map[string]string{product.ImageThumb: "/" + id}}
}

func storedProduct() *product.Product {
	return &product.Product{
		ID:       prodID,
		Number:   3,
		Name:     "Minimal Wallet",
		Slug:     "minimal-wallet",
		Category: product.Bags,
		Images:   []product.Image{img("a", 0), img("b", 1), img("c", 2)},
		Variants: []product.Variant{
			{ID: variantA, Name: "Black", Suffix: "blk", Price: 300, StockMode: product.MadeToOrder, Images: []product.Image{img("b", 1)}},
			{ID: variantB, Name: "Brown", Suffix: "brn", Price: 300, StockMode: product.MadeToOrder},
		},
	}
}

func returnProduct(_ context.Context, p *product.Product, _ ...product.RetrieveOptsFunc) (*product.Product, error) {
	return p, nil
}

func TestCreateProductGeneratesUniqueSlug(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().SlugTaken(mock.Anything, "minimal-wallet", "").Return(true, nil)
	d.repo.EXPECT().SlugTaken(mock.Anything, "minimal-wallet-2", "").Return(false, nil)
	d.counter.EXPECT().AddOneToProduct(mock.Anything, adminClaims, product.Bags.Code()).Return(4, nil)
	d.repo.EXPECT().CreateProduct(mock.Anything, mock.Anything).RunAndReturn(returnProduct)

	in := newInput()
	in.Images = []product.Image{img("smuggled", 0)}
	got, err := d.svc.CreateProduct(t.Context(), adminClaims, in)
	require.NoError(t, err)
	assert.Equal(t, "minimal-wallet-2", got.Slug)
	assert.Empty(t, got.Images, "images can't be set through the form")
	assert.Equal(t, product.MadeToOrder, got.Variants[0].StockMode)
}

func TestCreateProductNormalizesStaffSlug(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().SlugTaken(mock.Anything, "the-wallet", "").Return(false, nil)
	d.counter.EXPECT().AddOneToProduct(mock.Anything, adminClaims, product.Bags.Code()).Return(4, nil)
	d.repo.EXPECT().CreateProduct(mock.Anything, mock.Anything).RunAndReturn(returnProduct)

	in := newInput()
	in.Slug = "  The Wallet!! "
	got, err := d.svc.CreateProduct(t.Context(), adminClaims, in)
	require.NoError(t, err)
	assert.Equal(t, "the-wallet", got.Slug)
}

func TestCreateProductRejectsBadDeposit(t *testing.T) {
	d := newDeps(t)
	in := newInput()
	in.DepositPercent = 120
	_, err := d.svc.CreateProduct(t.Context(), adminClaims, in)
	var valerr *formmap.ValidationError
	assert.ErrorAs(t, err, &valerr)
}

func TestUpdateProductKeepsSlugAndImages(t *testing.T) {
	d := newDeps(t)
	stored := storedProduct()
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(stored, nil)
	d.repo.EXPECT().UpdateProductByID(mock.Anything, prodID, mock.Anything).RunAndReturn(func(_ context.Context, _ string, p *product.Product, _ ...product.RetrieveOptsFunc) (*product.Product, error) {
		return p, nil
	})

	in := newInput()
	in.Name = "Renamed Wallet"
	got, err := d.svc.UpdateProductByID(t.Context(), adminClaims, prodID, in)
	require.NoError(t, err)
	assert.Equal(t, "minimal-wallet", got.Slug, "an empty slug keeps the current one")
	assert.Empty(t, got.SlugHistory)
	assert.Equal(t, stored.Images, got.Images)
	v, _ := got.VariantByID(variantA)
	assert.Equal(t, []product.Image{img("b", 1)}, v.Images)
}

func TestUpdateProductSlugChangeKeepsHistory(t *testing.T) {
	d := newDeps(t)
	stored := storedProduct()
	stored.SlugHistory = []string{"older"}
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(stored, nil)
	d.repo.EXPECT().SlugTaken(mock.Anything, "new-wallet", prodID).Return(false, nil)
	d.repo.EXPECT().UpdateProductByID(mock.Anything, prodID, mock.Anything).RunAndReturn(func(_ context.Context, _ string, p *product.Product, _ ...product.RetrieveOptsFunc) (*product.Product, error) {
		return p, nil
	})

	in := newInput()
	in.Slug = "new-wallet"
	got, err := d.svc.UpdateProductByID(t.Context(), adminClaims, prodID, in)
	require.NoError(t, err)
	assert.Equal(t, "new-wallet", got.Slug)
	assert.Equal(t, []string{"older", "minimal-wallet"}, got.SlugHistory)
}

func TestWritesForbiddenForNonWriters(t *testing.T) {
	for _, claims := range []*jwtadapter.AccessClaims{nil, customerClaims, moderatorClaims} {
		d := newDeps(t)
		_, err := d.svc.CreateProduct(t.Context(), claims, newInput())
		assert.ErrorIs(t, err, errs.ErrForbidden)
		_, err = d.svc.AddProductImage(t.Context(), claims, prodID, strings.NewReader("x"), "")
		assert.ErrorIs(t, err, errs.ErrForbidden)
		_, err = d.svc.UpdateProductImage(t.Context(), claims, prodID, "a", "", nil)
		assert.ErrorIs(t, err, errs.ErrForbidden)
		_, err = d.svc.ReorderProductImages(t.Context(), claims, prodID, []string{"a"})
		assert.ErrorIs(t, err, errs.ErrForbidden)
		_, err = d.svc.DeleteProductImage(t.Context(), claims, prodID, "a")
		assert.ErrorIs(t, err, errs.ErrForbidden)
	}
}

func TestAddProductImage(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
	d.repo.EXPECT().UpdateProductImages(mock.Anything, prodID, mock.Anything, map[string][]product.Image(nil)).
		RunAndReturn(func(_ context.Context, _ string, imgs []product.Image, _ map[string][]product.Image) (*product.Product, error) {
			return &product.Product{ID: prodID, Images: imgs}, nil
		})

	got, err := d.svc.AddProductImage(t.Context(), adminClaims, prodID, strings.NewReader("newhash"), "  Black   wallet ")
	require.NoError(t, err)
	require.Len(t, got.Images, 4)
	added := got.Images[3]
	assert.Equal(t, "newhash", added.ID)
	assert.Equal(t, "Black wallet", added.Alt)
	assert.Equal(t, 3, added.Order)
	assert.Equal(t, "/uploads/products/"+prodID+"/newhash-medium.webp", added.Sizes[product.ImageMedium])
	assert.Len(t, d.storage.saved, len(product.ImageSizes))
}

func TestAddProductImageRejects(t *testing.T) {
	t.Run("invalid image", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
		_, err := d.svc.AddProductImage(t.Context(), adminClaims, prodID, strings.NewReader("bad"), "")
		assert.ErrorIs(t, err, errs.ErrInvalidImage)
		assert.Empty(t, d.storage.saved)
	})

	t.Run("duplicate", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
		_, err := d.svc.AddProductImage(t.Context(), adminClaims, prodID, strings.NewReader("a"), "")
		assert.ErrorIs(t, err, product.ErrDuplicateImage)
		assert.True(t, product.IsImageError(err))
	})

	t.Run("too many", func(t *testing.T) {
		d := newDeps(t)
		p := storedProduct()
		p.Images = make([]product.Image, product.MaxImagesPerProduct)
		d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(p, nil)
		_, err := d.svc.AddProductImage(t.Context(), adminClaims, prodID, strings.NewReader("x"), "")
		assert.ErrorIs(t, err, product.ErrTooManyImages)
	})

	t.Run("storage failure cleans up", func(t *testing.T) {
		d := newDeps(t)
		d.storage.failOn = "large"
		d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
		_, err := d.svc.AddProductImage(t.Context(), adminClaims, prodID, strings.NewReader("x"), "")
		assert.Error(t, err)
		assert.Len(t, d.storage.deleted, len(product.ImageSizes))
	})
}

func TestReorderProductImages(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
	d.repo.EXPECT().UpdateProductImages(mock.Anything, prodID, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, imgs []product.Image, variants map[string][]product.Image) (*product.Product, error) {
			assert.Equal(t, []string{"c", "a", "b"}, ids(imgs))
			assert.Equal(t, []int{0, 1, 2}, orders(imgs))
			// The variant's copy follows the new order.
			assert.Equal(t, 2, variants[variantA][0].Order)
			assert.Empty(t, variants[variantB])
			return &product.Product{}, nil
		})

	_, err := d.svc.ReorderProductImages(t.Context(), adminClaims, prodID, []string{"c", "a", "b"})
	require.NoError(t, err)
}

func TestReorderProductImagesRejectsStaleOrder(t *testing.T) {
	for name, order := range map[string][]string{
		"missing":   {"c", "a"},
		"duplicate": {"c", "a", "a"},
		"unknown":   {"c", "a", "z"},
		"extra":     {"c", "a", "b", "z"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps(t)
			d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
			_, err := d.svc.ReorderProductImages(t.Context(), adminClaims, prodID, order)
			assert.ErrorIs(t, err, errs.ErrInvalidID)
		})
	}
}

func TestUpdateProductImage(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
	d.repo.EXPECT().UpdateProductImages(mock.Anything, prodID, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, imgs []product.Image, variants map[string][]product.Image) (*product.Product, error) {
			assert.Equal(t, "Front", imgs[1].Alt)
			assert.Empty(t, variants[variantA], "b is unassigned from A")
			assert.Equal(t, []string{"b"}, ids(variants[variantB]))
			assert.Equal(t, "Front", variants[variantB][0].Alt)
			return &product.Product{}, nil
		})

	_, err := d.svc.UpdateProductImage(t.Context(), adminClaims, prodID, "b", "Front", []string{variantB})
	require.NoError(t, err)
}

func TestUpdateProductImageUnknownVariant(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
	_, err := d.svc.UpdateProductImage(t.Context(), adminClaims, prodID, "b", "", []string{"01J00000000000000000000026"})
	assert.ErrorIs(t, err, errs.ErrInvalidID)
}

func TestDeleteProductImageRolledBackKeepsFiles(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
	d.repo.EXPECT().UpdateProductImages(mock.Anything, prodID, mock.Anything, mock.Anything).Return(&product.Product{}, nil)

	err := d.tx.WithinTx(t.Context(), func(ctx context.Context) error {
		_, err := d.svc.DeleteProductImage(ctx, adminClaims, prodID, "b")
		require.NoError(t, err)
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, d.storage.deleted)
}

func TestDeleteProductImage(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
	d.repo.EXPECT().UpdateProductImages(mock.Anything, prodID, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, imgs []product.Image, variants map[string][]product.Image) (*product.Product, error) {
			assert.Equal(t, []string{"a", "c"}, ids(imgs))
			assert.Empty(t, variants[variantA])
			return &product.Product{}, nil
		})

	err := d.tx.WithinTx(t.Context(), func(ctx context.Context) error {
		_, err := d.svc.DeleteProductImage(ctx, adminClaims, prodID, "b")
		assert.Empty(t, d.storage.deleted, "the files stay until the delete commits")
		return err
	})
	require.NoError(t, err)
	assert.Len(t, d.storage.deleted, len(product.ImageSizes))
	assert.Contains(t, d.storage.deleted, "products/"+prodID+"/b-thumb.webp")
}

func TestDeleteProductImageNotFound(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetProductByID(mock.Anything, prodID).Return(storedProduct(), nil)
	_, err := d.svc.DeleteProductImage(t.Context(), adminClaims, prodID, "zzz")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}

func ids(imgs []product.Image) []string {
	out := make([]string, len(imgs))
	for i, img := range imgs {
		out[i] = img.ID
	}
	return out
}

func orders(imgs []product.Image) []int {
	out := make([]int, len(imgs))
	for i, img := range imgs {
		out[i] = img.Order
	}
	return out
}

func TestCreateProductRejectsCategoryCode(t *testing.T) {
	d := newDeps(t)
	in := newInput()
	in.Category = "WLET" // a category code, not the enum
	_, err := d.svc.CreateProduct(t.Context(), adminClaims, in)
	var valerr *formmap.ValidationError
	assert.ErrorAs(t, err, &valerr)
}
