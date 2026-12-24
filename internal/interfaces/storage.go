package interfaces

import (
	"context"
	"io"
)

// Storage persists uploaded files under keys (slash-separated paths, e.g.
// "products/<id>/<hash>-thumb.webp") and serves them at public URLs.
type Storage interface {
	// Save writes r under key, replacing any existing file, and returns its
	// public URL.
	Save(ctx context.Context, r io.Reader, key string) (url string, err error)
	// Delete removes the file under key. Deleting a missing key isn't an
	// error.
	Delete(ctx context.Context, key string) error
}

// ImageRendition is one encoded size of a processed image.
type ImageRendition struct {
	// Width is the max dimension the rendition was bounded to.
	Width int
	Data  []byte
	// Ext is the file extension, without the dot (e.g. "webp").
	Ext string
}

// ImageProcessor validates an uploaded image and encodes it into renditions.
type ImageProcessor interface {
	// Process decodes the image in r and returns one rendition per width
	// (in the same order), and a hash of the original content. It returns
	// errs.ErrInvalidImage for unsupported or malformed input.
	Process(r io.Reader, widths []int) (renditions []ImageRendition, hash string, err error)
}

// FileStore keeps private files (e.g. payment proofs) under keys. Unlike
// Storage, its files have no public URL: they're only read back through
// Open, by handlers that authorize the request.
type FileStore interface {
	Save(ctx context.Context, r io.Reader, key string) (url string, err error)
	// Open returns the file under key, or an fs.ErrNotExist error.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}
