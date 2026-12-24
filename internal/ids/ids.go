// Package ids generates and checks the ULID identifiers used for every
// entity and child record.
package ids

import (
	"github.com/go-playground/validator/v10"
	"github.com/oklog/ulid/v2"
)

// New returns a new ULID: 26 Crockford base32 chars, sortable by creation
// time (monotonic within the same millisecond) and safe for concurrent use.
func New() string {
	return ulid.Make().String()
}

// Valid reports whether s is a well-formed ULID.
func Valid(s string) bool {
	_, err := ulid.ParseStrict(s)
	return err == nil
}

// Validate is a go-playground validator func for the `ulid` tag.
func Validate(fl validator.FieldLevel) bool {
	return Valid(fl.Field().String())
}
