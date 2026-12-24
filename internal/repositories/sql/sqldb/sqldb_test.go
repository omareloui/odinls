package sqldb_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
	"github.com/omareloui/odinls/internal/repositories/sql/sqlite"
)

var _ interfaces.Transactor = (*sqldb.DB)(nil)

const scratchSchema = `
CREATE TABLE things (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    note       TEXT NOT NULL DEFAULT '',
    meta       TEXT,
    seen_at    TIMESTAMP,
    due_at     TIMESTAMP,
    owner      TEXT,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
CREATE TABLE parts (
    id       TEXT PRIMARY KEY,
    thing_id TEXT NOT NULL REFERENCES things (id) ON DELETE CASCADE,
    label    TEXT NOT NULL,
    position INTEGER NOT NULL
);`

type meta struct {
	Tags  []string          `json:"tags"`
	Attrs map[string]string `json:"attrs"`
}

type base struct {
	ID        string    `db:"id"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

type thing struct {
	base
	Name    string            `db:"name"`
	Note    string            `db:"note"`
	Meta    sqldb.JSON[*meta] `db:"meta"`
	SeenAt  sqldb.Time        `db:"seen_at"`
	DueAt   sql.NullTime      `db:"due_at"`
	Owner   sql.NullString    `db:"owner"`
	Ignored string            `db:"-"`
	Parts   []part            // no tag: not a column
}

type part struct {
	ID       string `db:"id"`
	ThingID  string `db:"thing_id"`
	Label    string `db:"label"`
	Position int    `db:"position"`
}

func open(t *testing.T) *sqldb.DB {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"), 5*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Pool().ExecContext(ctx, scratchSchema)
	require.NoError(t, err)
	return db
}

func count(t *testing.T, db *sqldb.DB, table string) int {
	t.Helper()
	n, err := sqldb.Get[int](context.Background(), db, "SELECT COUNT(*) FROM "+table)
	require.NoError(t, err)
	return *n
}

func TestInsertAndGet(t *testing.T) {
	db, ctx := open(t), context.Background()

	seen := time.Date(2026, 5, 1, 13, 14, 15, 123456789, time.FixedZone("EET", 2*3600))
	in := &thing{
		Name:    "one",
		Meta:    sqldb.NewJSON(&meta{Tags: []string{"a", "b"}, Attrs: map[string]string{"k": "v"}}),
		SeenAt:  sqldb.Time{Time: seen},
		Owner:   sqldb.NullString("someone"),
		Ignored: "not stored",
	}
	before := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, sqldb.Insert(ctx, db, "things", in))

	assert.True(t, ids.Valid(in.ID), "id generated")
	assert.False(t, in.CreatedAt.Before(before))
	assert.Equal(t, in.CreatedAt, in.UpdatedAt)

	got, err := sqldb.Get[thing](ctx, db, "SELECT * FROM things WHERE id = ?", in.ID)
	require.NoError(t, err)
	assert.Equal(t, in.ID, got.ID)
	assert.Equal(t, "one", got.Name)
	assert.Equal(t, []string{"a", "b"}, got.Meta.V.Tags)
	assert.Equal(t, map[string]string{"k": "v"}, got.Meta.V.Attrs)
	assert.Equal(t, sqldb.Norm(seen), got.SeenAt.Time, "UTC, truncated to µs")
	assert.Equal(t, time.UTC, got.SeenAt.Location())
	assert.True(t, got.SeenAt.Equal(seen.Truncate(time.Microsecond)))
	assert.False(t, got.DueAt.Valid, "zero NullTime is NULL")
	assert.Equal(t, "someone", sqldb.StringFrom(got.Owner))
	assert.Equal(t, in.CreatedAt, got.CreatedAt, "timestamps survive a round trip")
	assert.Empty(t, got.Ignored)

	// A preset id and created_at are kept.
	created := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	preset := &thing{base: base{ID: ids.New(), CreatedAt: created}, Name: "two"}
	require.NoError(t, sqldb.Insert(ctx, db, "things", preset))
	got, err = sqldb.Get[thing](ctx, db, "SELECT * FROM things WHERE id = ?", preset.ID)
	require.NoError(t, err)
	assert.Equal(t, created, got.CreatedAt)
	assert.Nil(t, got.Meta.V, "NULL JSON is the zero value")
	assert.True(t, got.SeenAt.IsZero(), "NULL Time is the zero time")
	assert.False(t, got.Owner.Valid)

	_, err = sqldb.Get[thing](ctx, db, "SELECT * FROM things WHERE id = ?", ids.New())
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	err = sqldb.Insert(ctx, db, "things", &thing{Name: "one"})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)

	assert.Error(t, sqldb.Insert(ctx, db, "things", thing{Name: "x"}), "needs a pointer")
}

func TestSelect(t *testing.T) {
	db, ctx := open(t), context.Background()

	rows, err := sqldb.Select[thing](ctx, db, "SELECT * FROM things")
	require.NoError(t, err)
	assert.NotNil(t, rows)
	assert.Empty(t, rows)

	for _, n := range []string{"a", "b", "c"} {
		require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: n}))
	}
	names, err := sqldb.Select[string](ctx, db, "SELECT name FROM things WHERE name <> ? ORDER BY name", "b")
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "c"}, names)
}

func TestUpdateByID(t *testing.T) {
	db, ctx := open(t), context.Background()

	th := &thing{Name: "one", Note: "first"}
	require.NoError(t, sqldb.Insert(ctx, db, "things", th))
	created, updated := th.CreatedAt, th.UpdatedAt

	time.Sleep(2 * time.Millisecond)
	th.Name, th.Note = "renamed", "second"
	th.CreatedAt = time.Time{} // never written by an update
	require.NoError(t, sqldb.UpdateByID(ctx, db, "things", th.ID, th, "note"))
	assert.True(t, th.UpdatedAt.After(updated), "updated_at stamped")

	got, err := sqldb.Get[thing](ctx, db, "SELECT * FROM things WHERE id = ?", th.ID)
	require.NoError(t, err)
	assert.Equal(t, "renamed", got.Name)
	assert.Equal(t, "first", got.Note, "skipped column untouched")
	assert.Equal(t, created, got.CreatedAt)
	assert.Equal(t, th.UpdatedAt, got.UpdatedAt)

	err = sqldb.UpdateByID(ctx, db, "things", ids.New(), th)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}

func TestExec(t *testing.T) {
	db, ctx := open(t), context.Background()
	for _, n := range []string{"a", "b"} {
		require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: n}))
	}

	n, err := sqldb.Exec(ctx, db, "UPDATE things SET note = ?", "x")
	require.NoError(t, err)
	assert.EqualValues(t, 2, n)

	require.NoError(t, sqldb.ExecOne(ctx, db, "UPDATE things SET note = ? WHERE name = ?", "y", "a"))
	err = sqldb.ExecOne(ctx, db, "UPDATE things SET note = ? WHERE name = ?", "y", "missing")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}

func TestReplaceChildrenAndAttach(t *testing.T) {
	db, ctx := open(t), context.Background()

	a, b := &thing{Name: "a"}, &thing{Name: "b"}
	require.NoError(t, sqldb.Insert(ctx, db, "things", a))
	require.NoError(t, sqldb.Insert(ctx, db, "things", b))

	partsA := []part{{Label: "a1", Position: 0}, {Label: "a2", Position: 1}}
	require.NoError(t, sqldb.ReplaceChildren(ctx, db, "parts", "thing_id", a.ID, partsA))
	for _, p := range partsA {
		assert.True(t, ids.Valid(p.ID), "ids written back")
		assert.Equal(t, a.ID, p.ThingID, "parent set")
	}

	// Enough rows to need several statements.
	many := make([]part, 700)
	for i := range many {
		many[i] = part{Label: "b", Position: i}
	}
	require.NoError(t, sqldb.ReplaceChildren(ctx, db, "parts", "thing_id", b.ID, many))
	assert.Equal(t, 702, count(t, db, "parts"))

	// Replacing swaps the old rows.
	require.NoError(t, sqldb.ReplaceChildren(ctx, db, "parts", "thing_id", b.ID, many[:2]))
	assert.Equal(t, 4, count(t, db, "parts"))

	c := &thing{Name: "c"}
	require.NoError(t, sqldb.Insert(ctx, db, "things", c))

	parents := []thing{*a, *b, *c}
	q, args, err := sqldb.In("SELECT * FROM parts WHERE thing_id IN (?) ORDER BY thing_id, position",
		[]string{a.ID, b.ID, c.ID})
	require.NoError(t, err)
	children, err := sqldb.Select[part](ctx, db, q, args...)
	require.NoError(t, err)

	calls := 0
	sqldb.Attach(parents, children,
		func(p *thing) string { return p.ID },
		func(c *part) string { return c.ThingID },
		func(p *thing, cs []part) { calls++; p.Parts = cs })
	assert.Equal(t, 3, calls)
	assert.Equal(t, []string{"a1", "a2"}, []string{parents[0].Parts[0].Label, parents[0].Parts[1].Label})
	assert.Len(t, parents[1].Parts, 2)
	assert.Nil(t, parents[2].Parts)

	// Emptying.
	require.NoError(t, sqldb.ReplaceChildren(ctx, db, "parts", "thing_id", a.ID, []part(nil)))
	assert.Equal(t, 2, count(t, db, "parts"))

	// A failing insert rolls the delete back.
	bad := []part{{ID: "dup", Label: "x"}, {ID: "dup", Label: "y"}}
	err = sqldb.ReplaceChildren(ctx, db, "parts", "thing_id", b.ID, bad)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
	assert.Equal(t, 2, count(t, db, "parts"))
}

func TestWhere(t *testing.T) {
	w := sqldb.NewWhere()
	assert.True(t, w.Empty())
	assert.Equal(t, "", w.String())
	assert.Empty(t, w.Args())

	w.And("status = ?", "NEW").And("a = ? OR b = ?", 1, 2).In("client_id", []string{"x", "y"})
	require.NoError(t, w.Err())
	assert.Equal(t, " WHERE (status = ?) AND (a = ? OR b = ?) AND (client_id IN (?, ?))", w.String())
	assert.Equal(t, []any{"NEW", 1, 2, "x", "y"}, w.Args())

	empty := sqldb.NewWhere().In("id", []string{})
	require.NoError(t, empty.Err())
	assert.Equal(t, " WHERE (1 = 0)", empty.String())

	assert.Error(t, sqldb.NewWhere().In("id", "nope").Err())

	db, ctx := open(t), context.Background()
	for _, n := range []string{"a", "b", "c"} {
		require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: n}))
	}
	w = sqldb.NewWhere().In("name", []string{"a", "c"}).And("note = ?", "")
	names, err := sqldb.Select[string](ctx, db, "SELECT name FROM things"+w.String()+" ORDER BY name", w.Args()...)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "c"}, names)

	w = sqldb.NewWhere().In("name", []string{})
	names, err = sqldb.Select[string](ctx, db, "SELECT name FROM things"+w.String(), w.Args()...)
	require.NoError(t, err)
	assert.Empty(t, names)
}

func TestJSON(t *testing.T) {
	j := sqldb.NewJSON(map[string]int{"a": 1})
	v, err := j.Value()
	require.NoError(t, err)
	assert.Equal(t, `{"a":1}`, v)

	var back sqldb.JSON[map[string]int]
	require.NoError(t, back.Scan(v))
	assert.Equal(t, map[string]int{"a": 1}, back.V)
	require.NoError(t, back.Scan([]byte(`{"b":2}`)))
	assert.Equal(t, map[string]int{"b": 2}, back.V, "scan replaces, not merges")
	require.NoError(t, back.Scan(nil))
	assert.Nil(t, back.V)
	assert.Error(t, back.Scan(42))
	assert.Error(t, back.Scan("{"))
}

func TestTimes(t *testing.T) {
	local := time.Date(2026, 1, 1, 10, 0, 0, 999_999_999, time.FixedZone("X", 3*3600))
	n := sqldb.Norm(local)
	assert.Equal(t, time.UTC, n.Location())
	assert.Equal(t, 999_999_000, n.Nanosecond())
	assert.True(t, sqldb.Norm(time.Time{}).IsZero())

	assert.False(t, sqldb.NullTime(time.Time{}).Valid)
	nt := sqldb.NullTime(local)
	assert.True(t, nt.Valid)
	assert.Equal(t, n, nt.Time)
	assert.True(t, sqldb.TimeFrom(sql.NullTime{}).IsZero())
	assert.Equal(t, n, sqldb.TimeFrom(sql.NullTime{Time: local, Valid: true}))

	v, err := sqldb.Time{}.Value()
	require.NoError(t, err)
	assert.Nil(t, v)
	v, err = sqldb.T(local).Value()
	require.NoError(t, err)
	assert.Equal(t, n, v)

	var st sqldb.Time
	require.NoError(t, st.Scan(nil))
	assert.True(t, st.IsZero())
	require.NoError(t, st.Scan(local))
	assert.Equal(t, n, st.Time)

	assert.False(t, sqldb.NullString("").Valid)
	assert.True(t, sqldb.NullString("x").Valid)
}

func TestCheckID(t *testing.T) {
	assert.NoError(t, sqldb.CheckID(ids.New()))
	assert.ErrorIs(t, sqldb.CheckID("507f1f77bcf86cd799439011"), errs.ErrInvalidID)
	assert.ErrorIs(t, sqldb.CheckID(""), errs.ErrInvalidID)
}

func TestWithinTxCommit(t *testing.T) {
	db, ctx := open(t), context.Background()

	var hooks []string
	err := db.WithinTx(ctx, func(ctx context.Context) error {
		assert.True(t, db.InTx(ctx))
		require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: "a"}))
		sqldb.AfterCommit(ctx, func() { hooks = append(hooks, "first") })
		sqldb.AfterCommit(ctx, func() { hooks = append(hooks, "second") })
		assert.Empty(t, hooks, "hooks wait for the commit")
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 1, count(t, db, "things"))
	assert.Equal(t, []string{"first", "second"}, hooks)
	assert.False(t, db.InTx(ctx))
}

func TestWithinTxRollbackOnError(t *testing.T) {
	db, ctx := open(t), context.Background()
	boom := errors.New("boom")

	ran := false
	err := db.WithinTx(ctx, func(ctx context.Context) error {
		require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: "a"}))
		sqldb.AfterCommit(ctx, func() { ran = true })
		return boom
	})
	assert.ErrorIs(t, err, boom)
	assert.Equal(t, 0, count(t, db, "things"))
	assert.False(t, ran, "AfterCommit dropped on rollback")
}

func TestWithinTxRollbackOnPanic(t *testing.T) {
	db, ctx := open(t), context.Background()

	assert.PanicsWithValue(t, "kaboom", func() {
		_ = db.WithinTx(ctx, func(ctx context.Context) error {
			require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: "a"}))
			panic("kaboom")
		})
	})
	assert.Equal(t, 0, count(t, db, "things"))

	// The connection went back to the pool in a usable state.
	require.NoError(t, db.WithinTx(ctx, func(ctx context.Context) error {
		return sqldb.Insert(ctx, db, "things", &thing{Name: "b"})
	}))
	assert.Equal(t, 1, count(t, db, "things"))
}

func TestWithinTxNestedJoins(t *testing.T) {
	db, ctx := open(t), context.Background()
	boom := errors.New("boom")

	var hooks []string
	err := db.WithinTx(ctx, func(outer context.Context) error {
		require.NoError(t, sqldb.Insert(outer, db, "things", &thing{Name: "outer"}))
		err := db.WithinTx(outer, func(inner context.Context) error {
			assert.Same(t, db.Q(outer), db.Q(inner), "same tx")
			sqldb.AfterCommit(inner, func() { hooks = append(hooks, "inner") })
			return sqldb.Insert(inner, db, "things", &thing{Name: "inner"})
		})
		require.NoError(t, err)
		assert.Empty(t, hooks, "inner hooks wait for the outer commit")
		return boom
	})
	assert.ErrorIs(t, err, boom)
	assert.Equal(t, 0, count(t, db, "things"), "inner work rolls back with the outer tx")
	assert.Empty(t, hooks)

	require.NoError(t, db.WithinTx(ctx, func(outer context.Context) error {
		return db.WithinTx(outer, func(inner context.Context) error {
			sqldb.AfterCommit(inner, func() { hooks = append(hooks, "inner") })
			return sqldb.Insert(inner, db, "things", &thing{Name: "inner"})
		})
	}))
	assert.Equal(t, 1, count(t, db, "things"))
	assert.Equal(t, []string{"inner"}, hooks)
}

func TestAfterCommitWithoutTx(t *testing.T) {
	ran := false
	sqldb.AfterCommit(context.Background(), func() { ran = true })
	assert.True(t, ran)
}

// busyDialect is sqlite with errBusy made retryable.
type busyDialect struct{ sqlite.Dialect }

var errBusy = errors.New("database is locked")

func (d busyDialect) Retryable(err error) bool {
	return errors.Is(err, errBusy) || d.Dialect.Retryable(err)
}

func TestWithinTxRetry(t *testing.T) {
	db := sqldb.New(open(t).Pool(), busyDialect{}, 5*time.Second)
	ctx := context.Background()

	attempts, hooks := 0, 0
	err := db.WithinTx(ctx, func(ctx context.Context) error {
		attempts++
		require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: "a"}))
		sqldb.AfterCommit(ctx, func() { hooks++ })
		if attempts < 3 {
			return errBusy
		}
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 3, attempts)
	assert.Equal(t, 1, hooks, "only the committed attempt's hooks run")
	assert.Equal(t, 1, count(t, db, "things"), "failed attempts rolled back")

	attempts = 0
	err = db.WithinTx(ctx, func(context.Context) error {
		attempts++
		return errBusy
	})
	assert.ErrorIs(t, err, errBusy)
	assert.Equal(t, sqldb.MaxTxAttempts, attempts)

	attempts = 0
	err = db.WithinTx(ctx, func(context.Context) error {
		attempts++
		return errs.ErrForbidden
	})
	assert.ErrorIs(t, err, errs.ErrForbidden)
	assert.Equal(t, 1, attempts, "other errors aren't retried")
}

func TestWithinTxRealBusy(t *testing.T) {
	// Two writers: the second BEGIN IMMEDIATE waits on busy_timeout for the
	// first to commit instead of failing.
	db, ctx := open(t), context.Background()

	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- db.WithinTx(ctx, func(ctx context.Context) error {
			if err := sqldb.Insert(ctx, db, "things", &thing{Name: "first"}); err != nil {
				return err
			}
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(release)
	}()
	require.NoError(t, db.WithinTx(ctx, func(ctx context.Context) error {
		return sqldb.Insert(ctx, db, "things", &thing{Name: "second"})
	}))
	require.NoError(t, <-done)
	assert.Equal(t, 2, count(t, db, "things"))
}

func TestDBAfterCommitStartsFresh(t *testing.T) {
	db, ctx := open(t), context.Background()

	ranHook := false
	err := db.WithinTx(ctx, func(ctx context.Context) error {
		require.NoError(t, sqldb.Insert(ctx, db, "things", &thing{Name: "a"}))
		db.AfterCommit(ctx, func(ctx context.Context) {
			ranHook = true
			assert.False(t, db.InTx(ctx), "hook ctx carries no committed tx")
			// A hook can run its own transaction.
			assert.NoError(t, db.WithinTx(ctx, func(ctx context.Context) error {
				return sqldb.Insert(ctx, db, "things", &thing{Name: "b"})
			}))
		})
		return nil
	})
	require.NoError(t, err)
	assert.True(t, ranHook)
	assert.Equal(t, 2, count(t, db, "things"))

	ran := false
	db.AfterCommit(ctx, func(context.Context) { ran = true })
	assert.True(t, ran, "no tx: runs now")
}
