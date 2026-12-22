package views

import (
	"testing"

	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/stretchr/testify/assert"
)

func TestFormatEGP(t *testing.T) {
	tests := map[float64]string{
		0:        "0 EGP",
		950:      "950 EGP",
		1250:     "1,250 EGP",
		1234567:  "1,234,567 EGP",
		99.5:     "99.50 EGP",
		1000.999: "1,001 EGP",
	}
	for in, want := range tests {
		assert.Equal(t, want, formatEGP(in), in)
	}
}

func TestShopQueryURL(t *testing.T) {
	assert.Equal(t, "/products", ShopQuery{Page: 1}.URL())
	q := ShopQuery{Category: product.Wallets, Query: "slim", Page: 2}
	assert.Equal(t, "/products?category=WALLETS&page=2&q=slim", q.URL())
	assert.Equal(t, "/products?category=WALLETS&page=2", q.CanonicalURL())
	assert.Equal(t, "/products?q=slim", q.withCategory("").URL(), "changing category resets the page")
}

func TestTruncate(t *testing.T) {
	assert.Equal(t, "short", truncate("short", 10))
	assert.Equal(t, "a slim wallet…", truncate("a slim wallet, hand stitched", 16))
}
