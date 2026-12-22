package product

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Minimalist Wallet":        "minimalist-wallet",
		"  Café Wallet — Black!  ": "cafe-wallet-black",
		"Card holder (v2)":         "card-holder-v2",
		"--already--dashed--":      "already-dashed",
		"محفظة":                    "",
		"محفظة Wallet":             "wallet",
		"ÜBER   Bag":               "uber-bag",
		"":                         "",
	}
	for in, want := range cases {
		got := Slugify(in)
		assert.Equal(t, want, got, "Slugify(%q)", in)
		assert.LessOrEqual(t, len(got), maxSlugLen)
	}
}

func TestSlugifyTruncates(t *testing.T) {
	got := Slugify(strings.Repeat("ab ", 60))
	assert.Len(t, got, maxSlugLen)
	assert.False(t, strings.HasSuffix(got, "-"))

	// A cut landing right after a dash drops it.
	got = Slugify(strings.Repeat("abcd ", 30))
	assert.LessOrEqual(t, len(got), maxSlugLen)
	assert.False(t, strings.HasSuffix(got, "-"))
}

func TestNormalizeSlug(t *testing.T) {
	assert.Equal(t, "custom-slug", normalizeSlug("Custom Slug", "Name"))
	assert.Equal(t, "the-name", normalizeSlug("", "The Name"))
	assert.Equal(t, "product", normalizeSlug("", "محفظة"))
}

func TestUniqueSlug(t *testing.T) {
	taken := map[string]bool{"wallet": true, "wallet-2": true}
	got, err := uniqueSlug("wallet", func(s string) (bool, error) { return taken[s], nil })
	require.NoError(t, err)
	assert.Equal(t, "wallet-3", got)

	got, err = uniqueSlug("bag", func(s string) (bool, error) { return taken[s], nil })
	require.NoError(t, err)
	assert.Equal(t, "bag", got)

	boom := errors.New("boom")
	_, err = uniqueSlug("bag", func(string) (bool, error) { return false, boom })
	assert.ErrorIs(t, err, boom)
}

func TestNextSlugHistory(t *testing.T) {
	assert.Equal(t, []string{"old"}, nextSlugHistory(nil, "old", "new"))
	assert.Equal(t, []string{"a", "old"}, nextSlugHistory([]string{"a"}, "old", "new"))
	// Renaming back to an old slug makes it current again.
	assert.Equal(t, []string{"b"}, nextSlugHistory([]string{"a"}, "b", "a"))
	// No change, no history.
	assert.Empty(t, nextSlugHistory(nil, "same", "same"))
	assert.Equal(t, []string{"old"}, nextSlugHistory([]string{"old"}, "old", "old"))
}
