package product_test

import (
	"testing"

	"github.com/omareloui/formmap"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func personalizedProduct() *product.Product {
	p := catalogProduct()
	p.Personalization = []product.PersonalizationField{
		{Key: "initials", Label: "Initials", Kind: product.PersonalizationText, MaxLen: 3, Required: true, Surcharge: 50},
		{Key: "thread", Label: "Thread", Kind: product.PersonalizationSelect, Options: []string{"Red", "Blue"}, Surcharge: 20},
	}
	return p
}

func TestResolvePersonalization(t *testing.T) {
	p := personalizedProduct()

	vals, err := p.ResolvePersonalization(map[string]string{"thread": "Blue", "initials": " OE "})
	require.NoError(t, err)
	assert.Equal(t, []product.PersonalizationValue{
		{Key: "initials", Label: "Initials", Value: "OE", Surcharge: 50},
		{Key: "thread", Label: "Thread", Value: "Blue", Surcharge: 20},
	}, vals, "in field order, trimmed")
	assert.Equal(t, 70.0, product.PersonalizationSurcharge(vals))

	vals, err = p.ResolvePersonalization(map[string]string{"initials": "AB", "thread": ""})
	require.NoError(t, err)
	assert.Len(t, vals, 1, "empty optional fields are skipped")

	for name, in := range map[string]map[string]string{
		"required missing": {"thread": "Red"},
		"too long":         {"initials": "ABCD"},
		"unknown option":   {"initials": "AB", "thread": "Green"},
		"unknown field":    {"initials": "AB", "color": "x"},
	} {
		_, err := p.ResolvePersonalization(in)
		assert.ErrorIs(t, err, product.ErrInvalidPersonalization, name)
	}

	_, err = p.ResolvePersonalization(map[string]string{"thread": "Red"})
	assert.EqualError(t, err, "Initials: required")
}

func TestResolveLinesPersonalized(t *testing.T) {
	d := newDeps(t)
	p := personalizedProduct() // 300 EGP, 30% deposit
	d.repo.EXPECT().GetProductsByVariantIDs(mock.Anything, mock.Anything).Return([]product.Product{*p}, nil)

	lines, err := d.svc.ResolveLines(t.Context(), nil, []product.LineRequest{
		{Key: "k1", VariantID: variantA, Quantity: 2, Personalization: map[string]string{"initials": "OE", "thread": "Red"}},
		{Key: "k2", VariantID: variantA, Quantity: 1, Personalization: map[string]string{"thread": "Red"}},
	})
	require.NoError(t, err)
	require.Len(t, lines, 2)

	ok := lines[0]
	assert.True(t, ok.OK())
	assert.Equal(t, "k1", ok.Key)
	assert.True(t, ok.Personalized())
	assert.Equal(t, 70.0, ok.Surcharge)
	assert.Equal(t, 370.0, ok.UnitPrice)
	assert.Equal(t, float64(product.DefaultCustomMinDepositPercent), ok.DepositPercent, "personalized pieces force the custom deposit")

	assert.Equal(t, product.LinePersonalization, lines[1].Issue)
	assert.Equal(t, "Initials: required", lines[1].IssueDetail)
}

func TestResolveLinesKeepsHigherProductDeposit(t *testing.T) {
	d := newDeps(t)
	p := personalizedProduct()
	p.DepositPercent = 80
	d.repo.EXPECT().GetProductsByVariantIDs(mock.Anything, mock.Anything).Return([]product.Product{*p}, nil)

	lines, err := d.svc.ResolveLines(t.Context(), nil, []product.LineRequest{
		{VariantID: variantA, Quantity: 1, Personalization: map[string]string{"initials": "OE"}},
	})
	require.NoError(t, err)
	assert.Equal(t, 80.0, lines[0].DepositPercent)
}

func TestCreateProductNormalizesPersonalization(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().SlugTaken(mock.Anything, mock.Anything, "").Return(false, nil)
	d.counter.EXPECT().AddOneToProduct(mock.Anything, adminClaims, product.Bags.Code()).Return(4, nil)
	d.repo.EXPECT().CreateProduct(mock.Anything, mock.Anything).RunAndReturn(returnProduct)

	in := newInput()
	in.Personalization = []product.PersonalizationField{
		{Label: "Your Initials", Kind: product.PersonalizationText, MaxLen: 3, Options: []string{"dropped"}},
		{Label: "Your initials", Kind: product.PersonalizationSelect, Options: []string{" Red ", "Red", "", "Blue"}},
	}
	got, err := d.svc.CreateProduct(t.Context(), adminClaims, in)
	require.NoError(t, err)
	require.Len(t, got.Personalization, 2)
	assert.Equal(t, "your-initials", got.Personalization[0].Key)
	assert.Nil(t, got.Personalization[0].Options, "text fields have no options")
	assert.Equal(t, "your-initials-2", got.Personalization[1].Key, "keys are unique")
	assert.Equal(t, []string{"Red", "Blue"}, got.Personalization[1].Options)
}

func TestCreateProductRejectsBadPersonalization(t *testing.T) {
	d := newDeps(t)

	in := newInput()
	in.Personalization = []product.PersonalizationField{
		{Label: "Thread", Kind: product.PersonalizationSelect},
		{Label: "", Kind: "OTHER"},
	}
	_, err := d.svc.CreateProduct(t.Context(), adminClaims, in)
	var verr *formmap.ValidationError
	require.ErrorAs(t, err, &verr)
	assert.Contains(t, verr.Errors, "Personalization[0].Options")
	assert.Contains(t, verr.Errors, "Personalization[1].Label")
	assert.Contains(t, verr.Errors, "Personalization[1].Kind")
}
