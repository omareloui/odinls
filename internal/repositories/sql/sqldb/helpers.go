package sqldb

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/omareloui/odinls/internal/errs"
)

// maxBindVars caps the placeholders of one bulk insert (SQLite's historical
// limit, well below postgres').
const maxBindVars = 999

// Get scans a single row into a T. No row → errs.ErrDocumentNotFound.
func Get[T any](ctx context.Context, db *DB, q string, args ...any) (*T, error) {
	ctx, cancel := db.withTimeout(ctx)
	defer cancel()
	var out T
	if err := db.Q(ctx).GetContext(ctx, &out, db.Rebind(q), args...); err != nil {
		return nil, db.dialect.MapError(err)
	}
	return &out, nil
}

// Select scans every row into a []T, which is never nil.
func Select[T any](ctx context.Context, db *DB, q string, args ...any) ([]T, error) {
	ctx, cancel := db.withTimeout(ctx)
	defer cancel()
	out := []T{}
	if err := db.Q(ctx).SelectContext(ctx, &out, db.Rebind(q), args...); err != nil {
		return nil, db.dialect.MapError(err)
	}
	return out, nil
}

// Exec runs a statement and returns the rows it affected.
func Exec(ctx context.Context, db *DB, q string, args ...any) (int64, error) {
	ctx, cancel := db.withTimeout(ctx)
	defer cancel()
	res, err := db.Q(ctx).ExecContext(ctx, db.Rebind(q), args...)
	if err != nil {
		return 0, db.dialect.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	return n, nil
}

// ExecOne is Exec that fails with errs.ErrDocumentNotFound when no row was
// affected: a missing row, a stale version (optimistic concurrency) or an
// unmet condition (e.g. not enough stock).
func ExecOne(ctx context.Context, db *DB, q string, args ...any) error {
	n, err := Exec(ctx, db, q, args...)
	if err != nil {
		return err
	}
	if n == 0 {
		return errs.ErrDocumentNotFound
	}
	return nil
}

// Insert inserts row (a pointer to a struct with `db` tags) into table. An
// empty `id` gets a new ULID, a zero `created_at` gets now and `updated_at`
// is set to now; the generated values are written back to row.
func Insert(ctx context.Context, db *DB, table string, row any) error {
	v, err := rowOf(row)
	if err != nil {
		return err
	}
	cols := columnsOf(v.Type())
	prepareInsert(v, cols, Now(), "", "")
	q := fmt.Sprintf("INSERT INTO %s (%s) VALUES %s",
		table, strings.Join(names(cols), ", "), placeholders(len(cols)))
	_, err = Exec(ctx, db, q, values(v, cols)...)
	return err
}

// UpdateByID sets every column of row except id, created_at and skip on the
// row of table with the given id, stamping `updated_at` with now (written
// back to row). No such row → errs.ErrDocumentNotFound.
func UpdateByID(ctx context.Context, db *DB, table, id string, row any, skip ...string) error {
	v, err := rowOf(row)
	if err != nil {
		return err
	}
	now := Now()
	var (
		sets []string
		args []any
	)
	for _, c := range columnsOf(v.Type()) {
		if c.name == "id" || c.name == "created_at" || slices.Contains(skip, c.name) {
			continue
		}
		f := v.FieldByIndex(c.index)
		if c.name == "updated_at" {
			stampTime(f, now, true)
		}
		sets = append(sets, c.name+" = ?")
		args = append(args, columnValue(f))
	}
	if len(sets) == 0 {
		return fmt.Errorf("sqldb: nothing to update on %s", table)
	}
	q := fmt.Sprintf("UPDATE %s SET %s WHERE id = ?", table, strings.Join(sets, ", "))
	return ExecOne(ctx, db, q, append(args, id)...)
}

// ReplaceChildren swaps the rows of table owned by parentID (through
// parentCol) for rows, in the current transaction (or a new one). Each row
// gets parentCol set and, like Insert, its id and timestamps generated.
func ReplaceChildren[C any](ctx context.Context, db *DB, table, parentCol, parentID string, rows []C) error {
	if reflect.TypeFor[C]().Kind() != reflect.Struct {
		return fmt.Errorf("sqldb: ReplaceChildren needs struct rows, got %s", reflect.TypeFor[C]())
	}
	cols := columnsOf(reflect.TypeFor[C]())
	return db.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := Exec(ctx, db, fmt.Sprintf("DELETE FROM %s WHERE %s = ?", table, parentCol), parentID); err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}

		now := Now()
		perStmt := max(1, maxBindVars/len(cols))
		head := fmt.Sprintf("INSERT INTO %s (%s) VALUES ", table, strings.Join(names(cols), ", "))
		row := placeholders(len(cols))
		for chunk := range slices.Chunk(rows, perStmt) {
			var (
				tuples = make([]string, len(chunk))
				args   = make([]any, 0, len(chunk)*len(cols))
			)
			for i := range chunk {
				v := reflect.ValueOf(&chunk[i]).Elem()
				prepareInsert(v, cols, now, parentCol, parentID)
				tuples[i] = row
				args = append(args, values(v, cols)...)
			}
			if _, err := Exec(ctx, db, head+strings.Join(tuples, ", "), args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// Attach stitches children loaded in one query (`WHERE parent_id IN (...)`)
// onto their parents, keeping the children's order. set gets every parent
// once, with nil when it has no children.
func Attach[P, C any](parents []P, children []C, parentKey func(*P) string, childKey func(*C) string, set func(*P, []C)) {
	byParent := make(map[string][]C, len(parents))
	for i := range children {
		k := childKey(&children[i])
		byParent[k] = append(byParent[k], children[i])
	}
	for i := range parents {
		set(&parents[i], byParent[parentKey(&parents[i])])
	}
}

// In expands slice args of q into one placeholder each (`id IN (?)` with a
// []string). See sqlx.In.
func In(q string, args ...any) (string, []any, error) {
	return sqlx.In(q, args...)
}
