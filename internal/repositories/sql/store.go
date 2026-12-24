package sql

import (
	"context"
	"fmt"
	"math"

	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

// Counters ------------------------------------------------------------------

const (
	orderCounter         = "order"
	productCounterPrefix = "product:"
)

// increment bumps the named counter (creating it at 1) and returns its new
// value. Run in the transaction that uses the value, a rollback takes the
// bump back too, so numbers have no gaps.
func (r *repo) increment(ctx context.Context, name string) (int64, error) {
	v, err := sqldb.Get[int64](ctx, r.db,
		`INSERT INTO counters (name, value) VALUES (?, 1)
		 ON CONFLICT (name) DO UPDATE SET value = counters.value + 1
		 RETURNING value`, name)
	if err != nil {
		return 0, err
	}
	return *v, nil
}

func (r *repo) AddOneToProduct(ctx context.Context, category string) (uint8, error) {
	v, err := r.increment(ctx, productCounterPrefix+category)
	if err != nil {
		return 0, err
	}
	if v > math.MaxUint8 {
		return 0, fmt.Errorf("product numbers of category %q ran out (%d)", category, v)
	}
	return uint8(v), nil
}

func (r *repo) AddOneToOrder(ctx context.Context) (uint, error) {
	v, err := r.increment(ctx, orderCounter)
	if err != nil {
		return 0, err
	}
	return uint(v), nil
}

// Store settings ------------------------------------------------------------

// storeSettingsID is the id of the single store_settings row.
const storeSettingsID = 1

type settingsRow struct {
	ID            int        `db:"id"`
	WhatsApp      string     `db:"whatsapp"`
	Email         string     `db:"email"`
	Instagram     string     `db:"instagram"`
	Facebook      string     `db:"facebook"`
	Address       string     `db:"address"`
	MapsURL       string     `db:"maps_url"`
	SiteURL       string     `db:"site_url"`
	PickupEnabled bool       `db:"pickup_enabled"`
	InstaPay      string     `db:"instapay"`
	VodafoneCash  string     `db:"vodafone_cash"`
	UpdatedAt     sqldb.Time `db:"updated_at"`
}

func (r *repo) GetStoreSettings(ctx context.Context) (*settings.StoreSettings, error) {
	row, err := sqldb.Get[settingsRow](ctx, r.db, `SELECT * FROM store_settings WHERE id = ?`, storeSettingsID)
	if err != nil {
		return nil, err
	}
	return &settings.StoreSettings{
		ID:            settings.StoreDocID,
		WhatsApp:      row.WhatsApp,
		Email:         row.Email,
		Instagram:     row.Instagram,
		Facebook:      row.Facebook,
		Address:       row.Address,
		MapsURL:       row.MapsURL,
		SiteURL:       row.SiteURL,
		PickupEnabled: row.PickupEnabled,
		InstaPay:      row.InstaPay,
		VodafoneCash:  row.VodafoneCash,
		UpdatedAt:     row.UpdatedAt.Time,
	}, nil
}

func (r *repo) UpsertStoreSettings(ctx context.Context, s *settings.StoreSettings) (*settings.StoreSettings, error) {
	updatedAt := s.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = sqldb.Now()
	}
	_, err := sqldb.Exec(ctx, r.db, `INSERT INTO store_settings
		(id, whatsapp, email, instagram, facebook, address, maps_url, site_url, pickup_enabled, instapay, vodafone_cash, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			whatsapp = excluded.whatsapp, email = excluded.email,
			instagram = excluded.instagram, facebook = excluded.facebook,
			address = excluded.address, maps_url = excluded.maps_url,
			site_url = excluded.site_url, pickup_enabled = excluded.pickup_enabled,
			instapay = excluded.instapay, vodafone_cash = excluded.vodafone_cash,
			updated_at = excluded.updated_at`,
		storeSettingsID, s.WhatsApp, s.Email, s.Instagram, s.Facebook, s.Address, s.MapsURL,
		s.SiteURL, s.PickupEnabled, s.InstaPay, s.VodafoneCash, sqldb.T(updatedAt))
	if err != nil {
		return nil, err
	}
	return r.GetStoreSettings(ctx)
}

// Shipping zones ------------------------------------------------------------

type zoneRow struct {
	Governorate   shipping.Governorate `db:"governorate"`
	Fee           float64              `db:"fee"`
	Enabled       bool                 `db:"enabled"`
	EstimatedDays int                  `db:"estimated_days"`
	UpdatedAt     sqldb.Time           `db:"updated_at"`
}

func (row *zoneRow) toDomain() shipping.Zone {
	return shipping.Zone{
		Governorate:   row.Governorate,
		Fee:           row.Fee,
		Enabled:       row.Enabled,
		EstimatedDays: row.EstimatedDays,
		UpdatedAt:     row.UpdatedAt.Time,
	}
}

func (r *repo) GetShippingZones(ctx context.Context) ([]shipping.Zone, error) {
	rows, err := sqldb.Select[zoneRow](ctx, r.db, `SELECT * FROM shipping_zones ORDER BY governorate`)
	if err != nil {
		return nil, err
	}
	out := make([]shipping.Zone, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

func (r *repo) GetShippingZone(ctx context.Context, gov shipping.Governorate) (*shipping.Zone, error) {
	row, err := sqldb.Get[zoneRow](ctx, r.db, `SELECT * FROM shipping_zones WHERE governorate = ?`, gov)
	if err != nil {
		return nil, err
	}
	z := row.toDomain()
	return &z, nil
}

func (r *repo) UpsertShippingZone(ctx context.Context, z *shipping.Zone) (*shipping.Zone, error) {
	updatedAt := z.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = sqldb.Now()
	}
	_, err := sqldb.Exec(ctx, r.db, `INSERT INTO shipping_zones (governorate, fee, enabled, estimated_days, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (governorate) DO UPDATE SET
			fee = excluded.fee, enabled = excluded.enabled,
			estimated_days = excluded.estimated_days, updated_at = excluded.updated_at`,
		z.Governorate, z.Fee, z.Enabled, z.EstimatedDays, sqldb.T(updatedAt))
	if err != nil {
		return nil, err
	}
	return r.GetShippingZone(ctx, z.Governorate)
}
