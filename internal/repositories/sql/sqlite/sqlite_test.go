package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/migrations"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

func openMem(t *testing.T) *sqldb.DB {
	t.Helper()
	db, err := Open(context.Background(), ":memory:", 5*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func exec(t *testing.T, db *sqldb.DB, q string, args ...any) {
	t.Helper()
	_, err := sqldb.Exec(context.Background(), db, q, args...)
	require.NoError(t, err)
}

func TestMigrationsUpAndDown(t *testing.T) {
	db := openMem(t)
	ctx := context.Background()

	tables, err := sqldb.Select[string](ctx, db,
		"SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'products_fts_%' ORDER BY name")
	require.NoError(t, err)
	assert.Subset(t, tables, []string{
		"users", "craftsmen", "user_tokens", "clients", "client_contacts", "client_addresses",
		"suppliers", "materials", "counters", "store_settings", "shipping_zones",
		"products", "product_slug_history", "product_variants", "variant_materials", "products_fts",
		"orders", "order_items", "order_price_addons", "order_received_amounts", "order_refunds",
		"order_status_history", "order_payment_proofs", "payments", "payment_refunds",
		"custom_requests", "custom_request_images", "custom_request_messages", "carts", "cart_items",
	})

	fk, err := sqldb.Get[int](ctx, db, "PRAGMA foreign_keys")
	require.NoError(t, err)
	assert.Equal(t, 1, *fk)

	// Up is idempotent.
	require.NoError(t, Migrate(ctx, db.Pool().DB))

	p, err := goose.NewProvider(goose.DialectSQLite3, db.Pool().DB, migrations.SQLite())
	require.NoError(t, err)
	_, err = p.DownTo(ctx, 0)
	require.NoError(t, err)
	left, err := sqldb.Select[string](ctx, db,
		"SELECT name FROM sqlite_master WHERE type IN ('table', 'trigger') AND name NOT LIKE 'sqlite_%' AND name <> 'goose_db_version'")
	require.NoError(t, err)
	assert.Empty(t, left, "down drops everything")
}

func TestPragmasOnFile(t *testing.T) {
	db, err := Open(context.Background(), t.TempDir()+"/x.db", time.Second)
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()

	mode, err := sqldb.Get[string](ctx, db, "PRAGMA journal_mode")
	require.NoError(t, err)
	assert.Equal(t, "wal", *mode)
	busy, err := sqldb.Get[int](ctx, db, "PRAGMA busy_timeout")
	require.NoError(t, err)
	assert.Equal(t, 5000, *busy)
	sync, err := sqldb.Get[int](ctx, db, "PRAGMA synchronous")
	require.NoError(t, err)
	assert.Equal(t, 1, *sync, "NORMAL")
}

func insertUser(t *testing.T, db *sqldb.DB, name string) string {
	t.Helper()
	id := ids.New()
	now := sqldb.Now()
	exec(t, db, `INSERT INTO users (id, username, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, name, name+"@example.com", now, now)
	return id
}

func insertClient(t *testing.T, db *sqldb.DB, name string, userID string) (string, error) {
	t.Helper()
	id := ids.New()
	now := sqldb.Now()
	_, err := sqldb.Exec(context.Background(), db,
		`INSERT INTO clients (id, user_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, sqldb.NullString(userID), name, now, now)
	return id, err
}

func TestMapError(t *testing.T) {
	db := openMem(t)
	ctx := context.Background()
	d := Dialect{}

	assert.Nil(t, d.MapError(nil))
	other := errors.New("other")
	assert.Same(t, other, d.MapError(other))

	_, err := sqldb.Get[string](ctx, db, "SELECT id FROM users WHERE id = ?", "nope")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	uid := insertUser(t, db, "alice")
	now := sqldb.Now()
	_, err = sqldb.Exec(ctx, db, `INSERT INTO users (id, username, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		ids.New(), "alice", "other@example.com", now, now)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "unique")
	_, err = sqldb.Exec(ctx, db, `INSERT INTO users (id, username, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		uid, "bob", "bob@example.com", now, now)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "primary key")

	_, err = sqldb.Exec(ctx, db, `INSERT INTO craftsmen (user_id, hourly_rate) VALUES (?, 10)`, ids.New())
	assert.ErrorIs(t, err, errs.ErrInvalidID, "foreign key")
}

func TestRetryable(t *testing.T) {
	d := Dialect{}
	assert.False(t, d.Retryable(nil))
	assert.False(t, d.Retryable(errors.New("x")))

	// Hold the write lock on one connection; a second writer with no busy
	// timeout gets SQLITE_BUSY.
	path := t.TempDir() + "/busy.db"
	a, err := Open(context.Background(), path, time.Second)
	require.NoError(t, err)
	defer a.Close()
	ctx := context.Background()

	conn, err := a.Pool().Conn(ctx)
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.ExecContext(ctx, "PRAGMA busy_timeout = 0")
	require.NoError(t, err)

	hold := make(chan struct{})
	locked := make(chan struct{})
	go func() {
		_ = a.WithinTx(ctx, func(ctx context.Context) error {
			_, err := sqldb.Exec(ctx, a, "INSERT INTO counters (name, value) VALUES ('x', 1)")
			close(locked)
			<-hold
			return err
		})
	}()
	<-locked
	_, err = conn.ExecContext(ctx, "INSERT INTO counters (name, value) VALUES ('y', 1)")
	close(hold)
	require.Error(t, err)
	assert.True(t, d.Retryable(err), "busy is retryable: %v", err)
	assert.False(t, errors.Is(d.MapError(err), errs.ErrDocumentAlreadyExists))
}

func TestConstraints(t *testing.T) {
	db := openMem(t)
	ctx := context.Background()

	uid := insertUser(t, db, "alice")

	// One client per user; unlinked clients are unrestricted.
	_, err := insertClient(t, db, "Alice", uid)
	require.NoError(t, err)
	_, err = insertClient(t, db, "Alice 2", uid)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
	cid, err := insertClient(t, db, "Walk-in 1", "")
	require.NoError(t, err)
	_, err = insertClient(t, db, "Walk-in 2", "")
	require.NoError(t, err)

	// One default address per client.
	addr := `INSERT INTO client_addresses (id, client_id, governorate, city, street, phone, is_default) VALUES (?, ?, 'CAIRO', 'c', 's', '0100', ?)`
	exec(t, db, addr, ids.New(), cid, 1)
	exec(t, db, addr, ids.New(), cid, 0)
	_, err = sqldb.Exec(ctx, db, addr, ids.New(), cid, 1)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)

	// Counters: an upsert bumps and returns the value.
	for want := 1; want <= 3; want++ {
		v, err := sqldb.Get[int](ctx, db,
			`INSERT INTO counters (name, value) VALUES (?, 1) ON CONFLICT (name) DO UPDATE SET value = value + 1 RETURNING value`, "order")
		require.NoError(t, err)
		assert.Equal(t, want, *v)
	}

	// Stock can't go negative; the conditional decrement reports 0 rows.
	pid := ids.New()
	now := sqldb.Now()
	exec(t, db, `INSERT INTO products (id, name, category, slug, created_at, updated_at) VALUES (?, 'Wallet', 'WALLETS', 'wallet', ?, ?)`, pid, now, now)
	vid := ids.New()
	exec(t, db, `INSERT INTO product_variants (id, product_id, suffix, name, stock_mode, stock_qty) VALUES (?, ?, 'bk', 'Black', 'IN_STOCK', 2)`, vid, pid)
	dec := `UPDATE product_variants SET stock_qty = stock_qty - ? WHERE id = ? AND stock_mode = 'IN_STOCK' AND stock_qty >= ?`
	require.NoError(t, sqldb.ExecOne(ctx, db, dec, 2, vid, 2))
	assert.ErrorIs(t, sqldb.ExecOne(ctx, db, dec, 1, vid, 1), errs.ErrDocumentNotFound)
	_, err = sqldb.Exec(ctx, db, `UPDATE product_variants SET stock_qty = -1 WHERE id = ?`, vid)
	assert.Error(t, err, "CHECK (stock_qty >= 0)")

	// Online payments are recorded once per order.
	oid := ids.New()
	exec(t, db, `INSERT INTO orders (id, ref, client_id, status, created_at, updated_at) VALUES (?, 'ORD-1', ?, 'PENDING', ?, ?)`, oid, cid, now, now)
	ra := `INSERT INTO order_received_amounts (order_id, position, amount, date, payment_id) VALUES (?, ?, 10, ?, ?)`
	exec(t, db, ra, oid, 0, now, nil)
	exec(t, db, ra, oid, 1, now, nil)
	exec(t, db, ra, oid, 2, now, "pay-1")
	_, err = sqldb.Exec(ctx, db, ra, oid, 3, now, "pay-1")
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)

	// Deleting an order cascades to its children.
	exec(t, db, `DELETE FROM orders WHERE id = ?`, oid)
	n, err := sqldb.Get[int](ctx, db, `SELECT COUNT(*) FROM order_received_amounts`)
	require.NoError(t, err)
	assert.Zero(t, *n)

	// A material in use can't be deleted.
	sid := ids.New()
	exec(t, db, `INSERT INTO suppliers (id, name, created_at, updated_at) VALUES (?, 'S', ?, ?)`, sid, now, now)
	mid := ids.New()
	exec(t, db, `INSERT INTO materials (id, name, unit, supplier_id, created_at, updated_at) VALUES (?, 'Leather', 'sqft', ?, ?, ?)`, mid, sid, now, now)
	exec(t, db, `INSERT INTO variant_materials (variant_id, material_id, quantity) VALUES (?, ?, 1.5)`, vid, mid)
	_, err = sqldb.Exec(ctx, db, `DELETE FROM materials WHERE id = ?`, mid)
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	// Deleting a supplier unlinks its materials.
	exec(t, db, `DELETE FROM suppliers WHERE id = ?`, sid)
	sup, err := sqldb.Get[*string](ctx, db, `SELECT supplier_id FROM materials WHERE id = ?`, mid)
	require.NoError(t, err)
	assert.Nil(t, *sup)
}

func TestProductSearch(t *testing.T) {
	db := openMem(t)
	ctx := context.Background()
	now := sqldb.Now()

	add := func(name, desc, slug string) string {
		id := ids.New()
		exec(t, db, `INSERT INTO products (id, name, description, category, slug, created_at, updated_at) VALUES (?, ?, ?, 'WALLETS', ?, ?, ?)`,
			id, name, desc, slug, now, now)
		return id
	}
	wallet := add("Bifold Wallet", "Vegetable tanned leather", "bifold")
	card := add("Card Holder", "Slim wallet for cards", "card")
	add("Bookmark", "Leather bookmark", "bookmark")

	search := func(q string) []string {
		join, where, order, args := Dialect{}.ProductSearch(q)
		got, err := sqldb.Select[string](ctx, db,
			"SELECT products.id FROM products"+join+" WHERE "+where+" ORDER BY "+order, args...)
		require.NoError(t, err)
		return got
	}

	assert.Equal(t, []string{wallet, card}, search("wallet"), "name match ranks first")
	assert.Equal(t, []string{wallet}, search("bif"), "prefix")
	assert.Equal(t, []string{wallet}, search("wallet tanned"), "all words")
	assert.Empty(t, search(`"OR" NEAR(`), "FTS syntax is literal")
	assert.Empty(t, search("   "))

	// Triggers keep the index in sync.
	exec(t, db, `UPDATE products SET name = 'Long Wallet' WHERE id = ?`, card)
	assert.Contains(t, search("long"), card)
	exec(t, db, `DELETE FROM products WHERE id = ?`, wallet)
	assert.Equal(t, []string{card}, search("wallet"))
	n, err := sqldb.Get[int](ctx, db, `SELECT COUNT(*) FROM products_fts`)
	require.NoError(t, err)
	assert.Equal(t, 2, *n)
}

func TestMatchQuery(t *testing.T) {
	assert.Equal(t, `"a"* "b"*`, matchQuery(" a  b "))
	assert.Equal(t, `"say"* """hi"""*`, matchQuery(`say "hi"`))
	assert.Equal(t, `""`, matchQuery(""))
}

func TestTimeRoundTrip(t *testing.T) {
	db := openMem(t)
	ctx := context.Background()

	uid := insertUser(t, db, "alice")
	at := time.Date(2026, 3, 4, 5, 6, 7, 891234567, time.FixedZone("EET", 7200))
	exec(t, db, `INSERT INTO user_tokens (id, user_id, kind, hash, email, expires_at, created_at) VALUES (?, ?, 'VERIFY', 'h', 'e', ?, ?)`,
		ids.New(), uid, sqldb.Norm(at), sqldb.Now())

	got, err := sqldb.Get[time.Time](ctx, db, `SELECT expires_at FROM user_tokens`)
	require.NoError(t, err)
	assert.Equal(t, sqldb.Norm(at), *got)

	// Stored times compare in SQL in time order.
	n, err := sqldb.Get[int](ctx, db, `SELECT COUNT(*) FROM user_tokens WHERE expires_at > ?`, sqldb.Norm(at.Add(-time.Microsecond)))
	require.NoError(t, err)
	assert.Equal(t, 1, *n)
	n, err = sqldb.Get[int](ctx, db, `SELECT COUNT(*) FROM user_tokens WHERE expires_at > ?`, sqldb.Norm(at))
	require.NoError(t, err)
	assert.Equal(t, 0, *n)
	n, err = sqldb.Get[int](ctx, db, `SELECT COUNT(*) FROM user_tokens WHERE expires_at > ?`, sqldb.Norm(at.Truncate(time.Second)))
	require.NoError(t, err)
	assert.Equal(t, 1, *n, "whole seconds sort before fractions")
}
