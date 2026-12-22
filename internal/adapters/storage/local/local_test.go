package local

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveAndDelete(t *testing.T) {
	root := t.TempDir()
	s, err := New(root, "/uploads/")
	require.NoError(t, err)
	ctx := context.Background()

	url, err := s.Save(ctx, strings.NewReader("data"), "products/p1/abc-thumb.webp")
	require.NoError(t, err)
	assert.Equal(t, "/uploads/products/p1/abc-thumb.webp", url)

	b, err := os.ReadFile(filepath.Join(root, "products/p1/abc-thumb.webp"))
	require.NoError(t, err)
	assert.Equal(t, "data", string(b))

	require.NoError(t, s.Delete(ctx, "products/p1/abc-thumb.webp"))
	_, err = os.Stat(filepath.Join(root, "products/p1/abc-thumb.webp"))
	assert.True(t, os.IsNotExist(err))

	assert.NoError(t, s.Delete(ctx, "products/p1/missing.webp"), "deleting a missing key is fine")
}

func TestRejectsEscapingKeys(t *testing.T) {
	s, err := New(t.TempDir(), "/uploads")
	require.NoError(t, err)
	for _, key := range []string{"", "../x", "a/../../x", "/etc/passwd", `a\..\x`, "a//b", "./a"} {
		_, err := s.Save(context.Background(), strings.NewReader("x"), key)
		assert.ErrorIs(t, err, ErrInvalidKey, key)
		assert.ErrorIs(t, s.Delete(context.Background(), key), ErrInvalidKey, key)
	}
}
