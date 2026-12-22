package product

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestVariantIsAvailable(t *testing.T) {
	cases := []struct {
		name string
		v    Variant
		want bool
	}{
		{"made to order", Variant{StockMode: MadeToOrder}, true},
		{"unset mode is made to order", Variant{}, true},
		{"in stock", Variant{StockMode: InStock, StockQty: 2}, true},
		{"out of stock", Variant{StockMode: InStock, StockQty: 0}, false},
		{"hidden", Variant{StockMode: MadeToOrder, Hidden: true}, false},
		{"hidden in stock", Variant{StockMode: InStock, StockQty: 5, Hidden: true}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, c.v.IsAvailable())
		})
	}
}

func TestVariantLeadTime(t *testing.T) {
	assert.Equal(t, 3*time.Hour, (&Variant{StockMode: MadeToOrder, TimeToCraft: 3 * time.Hour}).LeadTime())
	assert.Zero(t, (&Variant{StockMode: InStock, StockQty: 1, TimeToCraft: 3 * time.Hour}).LeadTime())
	assert.Equal(t, 3*time.Hour, (&Variant{StockMode: InStock, StockQty: 0, TimeToCraft: 3 * time.Hour}).LeadTime())
}

func TestImages(t *testing.T) {
	a := Image{ID: "a", Order: 2, Sizes: map[string]string{ImageThumb: "/a-thumb", ImageLarge: "/a-large"}}
	b := Image{ID: "b", Order: 0, Sizes: map[string]string{ImageLarge: "/b-large"}}
	p := &Product{Images: []Image{a, b}}

	cover, ok := p.CoverImage()
	assert.True(t, ok)
	assert.Equal(t, "b", cover.ID)

	_, ok = (&Product{}).CoverImage()
	assert.False(t, ok)

	assert.Equal(t, "/a-thumb", a.URL(ImageThumb))
	assert.Equal(t, "/b-large", b.URL(ImageThumb), "falls back to another size")

	v := &Variant{}
	assert.Equal(t, []string{"b", "a"}, imageIDs(v.EffectiveImages(p)))
	v.Images = []Image{a}
	assert.Equal(t, []string{"a"}, imageIDs(v.EffectiveImages(p)))
}

func imageIDs(imgs []Image) []string {
	out := make([]string, len(imgs))
	for i, img := range imgs {
		out[i] = img.ID
	}
	return out
}

// TestCategoryValidationCoversEnums keeps the Category `oneof` tag in sync
// with CategoriesEnums.
func TestCategoryValidationCoversEnums(t *testing.T) {
	f, _ := reflect.TypeOf(Product{}).FieldByName("Category")
	tag := f.Tag.Get("validate")
	_, list, _ := strings.Cut(tag, "oneof=")
	got := strings.Fields(list)
	want := []string{}
	for _, c := range CategoriesEnums() {
		want = append(want, string(c))
	}
	assert.ElementsMatch(t, want, got)
}
