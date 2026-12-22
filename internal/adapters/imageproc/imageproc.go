// Package imageproc validates uploaded images and re-encodes them as resized
// WebP renditions.
package imageproc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"io"
	"net/http"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/webp"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

const (
	// maxPixels caps decoded image size, guarding against decompression
	// bombs that are small on the wire but huge in memory.
	maxPixels = 50_000_000
	quality   = 82
)

type Processor struct{}

func New() *Processor {
	return &Processor{}
}

func (p *Processor) Process(r io.Reader, widths []int) ([]interfaces.ImageRendition, string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, "", err
	}

	img, err := decode(data)
	if err != nil {
		return nil, "", err
	}

	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])[:20]

	out := make([]interfaces.ImageRendition, 0, len(widths))
	for _, w := range widths {
		resized := imaging.Fit(img, w, w, imaging.Lanczos)
		var buf bytes.Buffer
		if err := webp.Encode(&buf, resized, webp.Options{Quality: quality, Method: 4}); err != nil {
			return nil, "", fmt.Errorf("encoding webp: %w", err)
		}
		out = append(out, interfaces.ImageRendition{Width: w, Data: buf.Bytes(), Ext: "webp"})
	}

	return out, hash, nil
}

// decode sniffs the content type (the client-sent one isn't trusted), checks
// the dimensions, then decodes JPEG, PNG or WebP.
func decode(data []byte) (image.Image, error) {
	mime := http.DetectContentType(data)

	var (
		cfg image.Config
		err error
	)
	switch mime {
	case "image/jpeg", "image/png":
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
	case "image/webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(data))
	default:
		return nil, fmt.Errorf("%w: %s", errs.ErrInvalidImage, mime)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errs.ErrInvalidImage, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, fmt.Errorf("%w: %dx%d is too large", errs.ErrInvalidImage, cfg.Width, cfg.Height)
	}

	var img image.Image
	if mime == "image/webp" {
		img, err = webp.Decode(bytes.NewReader(data))
	} else {
		// AutoOrientation applies the EXIF rotation phones write.
		img, err = imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errs.ErrInvalidImage, err)
	}
	return img, nil
}
