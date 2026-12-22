package errs

import "errors"

var (
	ErrInvalidImage = errors.New("invalid or unsupported image")
	ErrFileTooLarge = errors.New("file too large")
)
