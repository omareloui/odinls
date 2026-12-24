// Package sql implements the repositories on a SQL database through sqldb.
// Engine specifics stay in the dialect; the queries here are written with
// `?` placeholders and portable SQL.
package sql

import (
	"context"

	"github.com/omareloui/odinls/internal/errs"
	repository "github.com/omareloui/odinls/internal/repositories"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type repo struct {
	db *sqldb.DB
}

var _ repository.Repository = (*repo)(nil)

// NewRepository returns the repository on db. Every method runs in the
// transaction carried by its ctx, if any; methods that write more than one
// statement open their own otherwise, so a single call is always atomic.
func NewRepository(db *sqldb.DB) repository.Repository {
	return &repo{db: db}
}

func (r *repo) tx(ctx context.Context, fn func(ctx context.Context) error) error {
	return r.db.WithinTx(ctx, fn)
}

// forUpdate is the row-lock suffix of a SELECT whose rows are about to be
// written in the same transaction.
func (r *repo) forUpdate() string {
	return r.db.Dialect().ForUpdate()
}

// selectIn is sqldb.Select for a query with `IN (?)` placeholders taking
// slices. Every slice must be non-empty.
func selectIn[T any](ctx context.Context, db *sqldb.DB, q string, args ...any) ([]T, error) {
	q, args, err := sqldb.In(q, args...)
	if err != nil {
		return nil, err
	}
	return sqldb.Select[T](ctx, db, q, args...)
}

// uniq returns the distinct non-empty strings of in, keeping their order.
func uniq(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// validIDs returns the distinct ids of in that are well formed; the others
// can't match anything.
func validIDs(in []string) []string {
	out := uniq(in)
	n := 0
	for _, id := range out {
		if sqldb.CheckID(id) == nil {
			out[n] = id
			n++
		}
	}
	return out[:n]
}

// checkIDs is sqldb.CheckID for every id.
func checkIDs(ids ...string) error {
	for _, id := range ids {
		if err := sqldb.CheckID(id); err != nil {
			return err
		}
	}
	return nil
}

// first returns the first element of rows, or errs.ErrDocumentNotFound.
func first[T any](rows []T, err error) (*T, error) {
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errs.ErrDocumentNotFound
	}
	return &rows[0], nil
}
