package sql

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/material"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/supplier"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
	"github.com/omareloui/odinls/internal/repositories/sql/sqlite"
)

// testRepo is a repository on a fresh, migrated database file. A file
// (rather than :memory:) gives the pool real concurrent connections, like
// production.
type testRepo struct {
	*repo
	t   *testing.T
	ctx context.Context
}

func newTestRepo(t *testing.T) *testRepo {
	t.Helper()
	db, err := sqlite.Open(context.Background(), t.TempDir()+"/test.db", 10*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &testRepo{repo: &repo{db: db}, t: t, ctx: context.Background()}
}

var seq atomic.Int64

// uniqueName returns prefix with a number unique to the test run.
func uniqueName(prefix string) string {
	return fmt.Sprintf("%s%d", prefix, seq.Add(1))
}

func (tr *testRepo) count(table string) int {
	tr.t.Helper()
	n, err := sqldb.Get[int](tr.ctx, tr.db, "SELECT COUNT(*) FROM "+table)
	require.NoError(tr.t, err)
	return *n
}

func (tr *testRepo) user(mods ...func(*user.User)) *user.User {
	tr.t.Helper()
	name := uniqueName("user")
	u := &user.User{
		Name:     user.Name{First: "Ada", Last: "Lovelace"},
		Username: name,
		Email:    name + "@example.com",
		Password: "hash",
	}
	for _, m := range mods {
		m(u)
	}
	got, err := tr.CreateUser(tr.ctx, u)
	require.NoError(tr.t, err)
	return got
}

func (tr *testRepo) client(mods ...func(*client.Client)) *client.Client {
	tr.t.Helper()
	c := &client.Client{Name: uniqueName("Client ")}
	for _, m := range mods {
		m(c)
	}
	got, err := tr.CreateClient(tr.ctx, c)
	require.NoError(tr.t, err)
	return got
}

func (tr *testRepo) supplier() *supplier.Supplier {
	tr.t.Helper()
	got, err := tr.CreateSupplier(tr.ctx, &supplier.Supplier{Name: uniqueName("Supplier "), Tags: []string{"leather"}})
	require.NoError(tr.t, err)
	return got
}

func (tr *testRepo) material(supplierID string) *material.Material {
	tr.t.Helper()
	got, err := tr.CreateMaterial(tr.ctx, &material.Material{
		Name: uniqueName("Material "), Unit: material.UnitFt2, PricePerUnit: 12.5, SupplierID: supplierID,
	})
	require.NoError(tr.t, err)
	return got
}

func variant(suffix string, mods ...func(*product.Variant)) product.Variant {
	v := product.Variant{
		Suffix:         suffix,
		Name:           "Variant " + suffix,
		Options:        map[string]string{"color": suffix},
		Price:          100,
		WholesalePrice: 70,
		TimeToCraft:    90 * time.Minute,
		StockMode:      product.MadeToOrder,
	}
	for _, m := range mods {
		m(&v)
	}
	return v
}

func (tr *testRepo) product(mods ...func(*product.Product)) *product.Product {
	tr.t.Helper()
	name := uniqueName("Product ")
	p := &product.Product{
		Name:        name,
		Description: "A handmade leather piece",
		Category:    product.Wallets,
		Slug:        uniqueName("product-"),
		Published:   true,
		Variants:    []product.Variant{variant("black")},
	}
	for _, m := range mods {
		m(p)
	}
	got, err := tr.CreateProduct(tr.ctx, p)
	require.NoError(tr.t, err)
	return got
}

func (tr *testRepo) order(clientID string, mods ...func(*order.Order)) *order.Order {
	tr.t.Helper()
	o := &order.Order{
		Ref:      uniqueName("REF"),
		ClientID: clientID,
		Status:   order.StatusPendingConfirmation,
		Items: []order.Item{{
			Progress: order.ItemProgressNotStarted,
			Quantity: 1,
			Snapshot: order.ItemSnapshot{
				ProductID: ids.New(), ProductName: "Wallet", Category: product.Wallets,
				VariantID: ids.New(), VariantName: "Black", Price: 100,
			},
		}},
		Timeline: order.Timeline{IssuanceDate: time.Now()},
	}
	for _, m := range mods {
		m(o)
	}
	got, err := tr.CreateOrder(tr.ctx, o)
	require.NoError(tr.t, err)
	return got
}
