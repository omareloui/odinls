package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func formRequest(method string, form url.Values) *http.Request {
	r := httptest.NewRequest(method, "/", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestParseOrderForm(t *testing.T) {
	form := url.Values{
		"client_id":             {"01J00000000000000000000014"},
		"status":                {"CONFIRMED"},
		"note":                  {"gift wrap"},
		"issuance_date":         {"2026-12-01"},
		"due_date":              {"2026-12-20T00:00:00Z"},
		"item_id-1":             {"01J00000000000000000000020"},
		"item_product-1":        {"p2"},
		"item_variant-1":        {"v2"},
		"item_quantity-1":       {"3"},
		"item_custom_price-1":   {"E£ 1,250.50"},
		"item_product-0":        {"p1"},
		"item_variant-0":        {"v1"},
		"item_quantity-0":       {"1"},
		"addon_kind-0":          {"SHIPPING"},
		"addon_amount-0":        {"E£ 60"},
		"addon_is_percentage-0": {"on"},
	}

	ord, err := parseOrderForm(formRequest(http.MethodPut, form))
	require.NoError(t, err)

	assert.Equal(t, "01J00000000000000000000014", ord.ClientID)
	assert.Equal(t, order.StatusConfirmed, ord.Status)
	assert.Equal(t, "gift wrap", ord.Note)
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), ord.Timeline.IssuanceDate)
	assert.Equal(t, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), ord.Timeline.DueDate)

	require.Len(t, ord.Items, 2)
	assert.Equal(t, "v1", ord.Items[0].Snapshot.VariantID)
	assert.Equal(t, "p1", ord.Items[0].Snapshot.ProductID)
	assert.Equal(t, uint16(1), ord.Items[0].Quantity)
	assert.Empty(t, ord.Items[0].ID)

	assert.Equal(t, "01J00000000000000000000020", ord.Items[1].ID)
	assert.Equal(t, "v2", ord.Items[1].Snapshot.VariantID)
	assert.Equal(t, uint16(3), ord.Items[1].Quantity)
	assert.Equal(t, 1250.5, ord.Items[1].CustomUnitPrice)

	require.Len(t, ord.PriceAddons, 1)
	assert.Equal(t, order.PriceAddon{Kind: order.PriceAddonKindShipping, Amount: 60, IsPercentage: true}, ord.PriceAddons[0])

	_, err = parseOrderForm(formRequest(http.MethodPost, url.Values{"issuance_date": {"not a date"}}))
	assert.Error(t, err)
	_, err = parseOrderForm(formRequest(http.MethodPost, url.Values{"item_quantity-0": {"-1"}}))
	assert.Error(t, err)
}

func TestPopulateProductForm(t *testing.T) {
	form := url.Values{
		"name":                          {"Wallet"},
		"category":                      {"BAGS"},
		"variant_id-0":                  {"01J00000000000000000000018"},
		"variant_name-0":                {"Black"},
		"variant_suffix-0":              {"blk"},
		"variant_time_to_craft-0":       {"90"},
		"variant_price-0":               {"300"},
		"variant_material_id-0-1":       {"m2"},
		"variant_material_quantity-0-1": {"0.5"},
		"variant_material_id-0-0":       {"m1"},
		"variant_material_quantity-0-0": {"2"},
		"variant_material_id-0-2":       {""},
		"variant_name-1":                {"Brown"},
		"variant_suffix-1":              {"brn"},
		"variant_wholesale_price-1":     {"150"},
		"slug":                          {"black-wallet"},
		"published":                     {"on"},
		"deposit_percent":               {"25"},
		"variant_hidden-0":              {"on"},
		"variant_stock_mode-1":          {"IN_STOCK"},
		"variant_stock_qty-1":           {"4"},
	}

	prod := new(product.Product)
	require.NoError(t, populateProductForm(formRequest(http.MethodPost, form), prod))

	assert.Equal(t, "Wallet", prod.Name)
	assert.Equal(t, product.CategoryEnum("BAGS"), prod.Category)
	require.Len(t, prod.Variants, 2)

	v := prod.Variants[0]
	assert.Equal(t, "01J00000000000000000000018", v.ID)
	assert.Equal(t, "Black", v.Name)
	assert.Equal(t, 90*time.Minute, v.TimeToCraft)
	assert.Equal(t, float64(300), v.Price)
	assert.Equal(t, []product.MaterialUsage{
		{MaterialID: "m1", Quantity: 2},
		{MaterialID: "m2", Quantity: 0.5},
	}, v.MaterialUsage)

	assert.Equal(t, "Brown", prod.Variants[1].Name)
	assert.Equal(t, float64(150), prod.Variants[1].WholesalePrice)
	assert.Empty(t, prod.Variants[1].MaterialUsage)

	assert.Equal(t, "black-wallet", prod.Slug)
	assert.True(t, prod.Published)
	assert.False(t, prod.Featured)
	assert.Equal(t, float64(25), prod.DepositPercent)
	assert.True(t, v.Hidden)
	assert.False(t, prod.Variants[1].Hidden)
	assert.Equal(t, product.InStock, prod.Variants[1].StockMode)
	assert.Equal(t, 4, prod.Variants[1].StockQty)

	err := populateProductForm(formRequest(http.MethodPost, url.Values{"variant_stock_qty-0": {"1.5"}}), new(product.Product))
	assert.Error(t, err)
}

func TestPopulateProductFormPersonalization(t *testing.T) {
	form := url.Values{
		"name":              {"Wallet"},
		"variant_name-0":    {"Black"},
		"pz_label-1":        {"Thread"},
		"pz_kind-1":         {"SELECT"},
		"pz_options-1":      {"Red\r\nBlue\n"},
		"pz_key-0":          {"initials"},
		"pz_label-0":        {"Initials"},
		"pz_kind-0":         {"TEXT"},
		"pz_max_len-0":      {"3"},
		"pz_required-0":     {"on"},
		"pz_surcharge-0":    {"E£ 50"},
		"unrelated_field-0": {"x"},
	}
	var prod product.Product
	require.NoError(t, populateProductForm(formRequest(http.MethodPost, form), &prod))
	require.Len(t, prod.Personalization, 2)
	assert.Equal(t, product.PersonalizationField{
		Key: "initials", Label: "Initials", Kind: product.PersonalizationText,
		MaxLen: 3, Required: true, Surcharge: 50,
	}, prod.Personalization[0])
	assert.Equal(t, []string{"Red", "Blue"}, prod.Personalization[1].Options)
	assert.False(t, prod.Personalization[1].Required)
}

func TestPersonalizationFromForm(t *testing.T) {
	got := personalizationFromForm(url.Values{
		"variant_id": {"v"},
		"p_initials": {"OE"},
		"p_":         {"ignored"},
		"p_thread":   {""},
	})
	assert.Equal(t, map[string]string{"initials": "OE", "thread": ""}, got)
	assert.Nil(t, personalizationFromForm(url.Values{"quantity": {"1"}}))
}
