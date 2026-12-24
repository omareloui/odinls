package sqldb

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
)

// JSON stores V as a JSON document (TEXT on sqlite, JSONB on postgres). Use
// it only for blobs always read and written whole.
type JSON[T any] struct{ V T }

// NewJSON wraps v.
func NewJSON[T any](v T) JSON[T] { return JSON[T]{V: v} }

func (j JSON[T]) Value() (driver.Value, error) {
	b, err := json.Marshal(j.V)
	if err != nil {
		return nil, fmt.Errorf("json column: %w", err)
	}
	return string(b), nil
}

func (j *JSON[T]) Scan(src any) error {
	var zero T
	j.V = zero
	var b []byte
	switch v := src.(type) {
	case nil:
		return nil
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		return fmt.Errorf("json column: unsupported source %T", src)
	}
	if len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, &j.V); err != nil {
		return fmt.Errorf("json column: %w", err)
	}
	return nil
}

// Norm puts t in the stored form: UTC, truncated to microseconds (postgres
// precision), so equality holds after a round trip.
func Norm(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return t.UTC().Truncate(time.Microsecond)
}

// Now is the current time in the stored form.
func Now() time.Time { return Norm(time.Now()) }

// Time is a nullable timestamp column: the zero time is stored as NULL and
// NULL reads back as the zero time. Values are normalized with Norm both
// ways.
type Time struct{ time.Time }

// T wraps t.
func T(t time.Time) Time { return Time{Norm(t)} }

func (t Time) Value() (driver.Value, error) {
	if t.IsZero() {
		return nil, nil
	}
	return Norm(t.Time), nil
}

func (t *Time) Scan(src any) error {
	var nt sql.NullTime
	if err := nt.Scan(src); err != nil {
		return err
	}
	t.Time = TimeFrom(nt)
	return nil
}

// NullTime maps the zero time to NULL.
func NullTime(t time.Time) sql.NullTime {
	if t.IsZero() {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: Norm(t), Valid: true}
}

// TimeFrom maps NULL to the zero time.
func TimeFrom(nt sql.NullTime) time.Time {
	if !nt.Valid {
		return time.Time{}
	}
	return Norm(nt.Time)
}

// NullString maps "" to NULL, for optional columns under a unique index or a
// foreign key.
func NullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

// StringFrom maps NULL to "".
func StringFrom(ns sql.NullString) string { return ns.String }

// CheckID rejects ids that aren't ULIDs.
func CheckID(id string) error {
	if !ids.Valid(id) {
		return errs.ErrInvalidID
	}
	return nil
}
