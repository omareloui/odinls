package imageproc

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/gen2brain/webp"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testImage(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	return img
}

func TestProcess(t *testing.T) {
	var jpg, pngb bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpg, testImage(1200, 600), nil))
	require.NoError(t, png.Encode(&pngb, testImage(200, 400)))

	for name, data := range map[string][]byte{"jpeg": jpg.Bytes(), "png": pngb.Bytes()} {
		t.Run(name, func(t *testing.T) {
			rends, hash, err := New().Process(bytes.NewReader(data), []int{320, 800, 1600})
			require.NoError(t, err)
			assert.Len(t, hash, 20)
			require.Len(t, rends, 3)

			src, _, err := image.DecodeConfig(bytes.NewReader(data))
			require.NoError(t, err)
			for _, r := range rends {
				assert.Equal(t, "webp", r.Ext)
				cfg, err := webp.DecodeConfig(bytes.NewReader(r.Data))
				require.NoError(t, err, "rendition is a valid webp")
				assert.LessOrEqual(t, max(cfg.Width, cfg.Height), r.Width)
				// Never upscaled.
				assert.LessOrEqual(t, cfg.Width, src.Width)
			}
		})
	}

	// The same content hashes the same.
	_, h1, _ := New().Process(bytes.NewReader(jpg.Bytes()), []int{100})
	_, h2, _ := New().Process(bytes.NewReader(jpg.Bytes()), []int{100})
	assert.Equal(t, h1, h2)
}

func TestProcessRejects(t *testing.T) {
	cases := map[string][]byte{
		"text":           []byte("hello, not an image"),
		"gif":            []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"truncated jpeg": {0xFF, 0xD8, 0xFF, 0xE0, 0x00},
		"empty":          {},
		"html as image":  []byte("<html><img src=x onerror=alert(1)></html>"),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := New().Process(bytes.NewReader(data), []int{320})
			assert.ErrorIs(t, err, errs.ErrInvalidImage)
		})
	}
}
