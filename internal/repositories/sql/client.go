package sql

import (
	"context"
	stdsql "database/sql"
	"maps"
	"slices"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type clientRow struct {
	ID                 string            `db:"id"`
	UserID             stdsql.NullString `db:"user_id"`
	Name               string            `db:"name"`
	Notes              string            `db:"notes"`
	WholesaleAsDefault bool              `db:"wholesale_as_default"`
	CreatedAt          sqldb.Time        `db:"created_at"`
	UpdatedAt          sqldb.Time        `db:"updated_at"`
}

type contactRow struct {
	ClientID string `db:"client_id"`
	Kind     string `db:"kind"`
	Label    string `db:"label"`
	Value    string `db:"value"`
	Position int    `db:"position"`
}

type addressRow struct {
	ID          string               `db:"id"`
	ClientID    string               `db:"client_id"`
	Label       string               `db:"label"`
	Governorate shipping.Governorate `db:"governorate"`
	City        string               `db:"city"`
	Street      string               `db:"street"`
	Building    string               `db:"building"`
	Notes       string               `db:"notes"`
	Phone       string               `db:"phone"`
	IsDefault   bool                 `db:"is_default"`
	Position    int                  `db:"position"`
}

const (
	contactPhone    = "PHONE"
	contactEmail    = "EMAIL"
	contactLink     = "LINK"
	contactLocation = "LOCATION"
)

// contactMaps pairs each contact kind with its map on ContactInfo.
func contactMaps(ci *client.ContactInfo) []struct {
	kind string
	m    *map[string]string
} {
	return []struct {
		kind string
		m    *map[string]string
	}{
		{contactPhone, &ci.PhoneNumbers},
		{contactEmail, &ci.Emails},
		{contactLink, &ci.Links},
		{contactLocation, &ci.Locations},
	}
}

func contactsFromDomain(ci client.ContactInfo) []contactRow {
	var rows []contactRow
	for _, cm := range contactMaps(&ci) {
		for i, label := range slices.Sorted(maps.Keys(*cm.m)) {
			rows = append(rows, contactRow{Kind: cm.kind, Label: label, Value: (*cm.m)[label], Position: i})
		}
	}
	return rows
}

func contactsToDomain(rows []contactRow) client.ContactInfo {
	var ci client.ContactInfo
	byKind := make(map[string]*map[string]string)
	for _, cm := range contactMaps(&ci) {
		byKind[cm.kind] = cm.m
	}
	for _, row := range rows {
		m := byKind[row.Kind]
		if m == nil {
			continue
		}
		if *m == nil {
			*m = map[string]string{}
		}
		(*m)[row.Label] = row.Value
	}
	return ci
}

func addressesFromDomain(addrs []client.Address) []addressRow {
	rows := make([]addressRow, len(addrs))
	for i, a := range addrs {
		rows[i] = addressRow{
			ID:          a.ID,
			Label:       a.Label,
			Governorate: a.Governorate,
			City:        a.City,
			Street:      a.Street,
			Building:    a.Building,
			Notes:       a.Notes,
			Phone:       a.Phone,
			IsDefault:   a.IsDefault,
			Position:    i,
		}
	}
	return rows
}

func (row *addressRow) toDomain() client.Address {
	return client.Address{
		ID:          row.ID,
		Label:       row.Label,
		Governorate: row.Governorate,
		City:        row.City,
		Street:      row.Street,
		Building:    row.Building,
		Notes:       row.Notes,
		Phone:       row.Phone,
		IsDefault:   row.IsDefault,
	}
}

// loadClients turns client rows into clients with their contacts and
// addresses (one query per child table).
func (r *repo) loadClients(ctx context.Context, rows []clientRow) ([]client.Client, error) {
	out := make([]client.Client, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
		out[i] = client.Client{
			ID:                 row.ID,
			UserID:             row.UserID.String,
			Name:               row.Name,
			Notes:              row.Notes,
			WholesaleAsDefault: row.WholesaleAsDefault,
			CreatedAt:          row.CreatedAt.Time,
			UpdatedAt:          row.UpdatedAt.Time,
		}
	}

	contacts, err := selectIn[contactRow](ctx, r.db,
		`SELECT * FROM client_contacts WHERE client_id IN (?) ORDER BY client_id, kind, position`, ids)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, contacts,
		func(c *client.Client) string { return c.ID },
		func(c *contactRow) string { return c.ClientID },
		func(c *client.Client, rows []contactRow) { c.ContactInfo = contactsToDomain(rows) })

	addrs, err := selectIn[addressRow](ctx, r.db,
		`SELECT * FROM client_addresses WHERE client_id IN (?) ORDER BY client_id, position`, ids)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, addrs,
		func(c *client.Client) string { return c.ID },
		func(a *addressRow) string { return a.ClientID },
		func(c *client.Client, rows []addressRow) {
			c.Addresses = make([]client.Address, len(rows))
			for i := range rows {
				c.Addresses[i] = rows[i].toDomain()
			}
		})
	return out, nil
}

func (r *repo) findClients(ctx context.Context, q string, args ...any) ([]client.Client, error) {
	rows, err := sqldb.Select[clientRow](ctx, r.db, q, args...)
	if err != nil {
		return nil, err
	}
	return r.loadClients(ctx, rows)
}

func (r *repo) findClient(ctx context.Context, q string, args ...any) (*client.Client, error) {
	return first(r.findClients(ctx, q+" LIMIT 1", args...))
}

// clientsByIDs loads the clients with ids, keyed by id.
func (r *repo) clientsByIDs(ctx context.Context, ids []string) (map[string]*client.Client, error) {
	ids = validIDs(ids)
	out := make(map[string]*client.Client, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := selectIn[clientRow](ctx, r.db, `SELECT * FROM clients WHERE id IN (?)`, ids)
	if err != nil {
		return nil, err
	}
	clients, err := r.loadClients(ctx, rows)
	if err != nil {
		return nil, err
	}
	for i := range clients {
		out[clients[i].ID] = &clients[i]
	}
	return out, nil
}

func (r *repo) GetClients(ctx context.Context) ([]client.Client, error) {
	return r.findClients(ctx, `SELECT * FROM clients ORDER BY created_at, id`)
}

func (r *repo) GetClientByID(ctx context.Context, id string) (*client.Client, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return r.findClient(ctx, `SELECT * FROM clients WHERE id = ?`, id)
}

func (r *repo) GetClientByUserID(ctx context.Context, userID string) (*client.Client, error) {
	if err := sqldb.CheckID(userID); err != nil {
		return nil, err
	}
	return r.findClient(ctx, `SELECT * FROM clients WHERE user_id = ?`, userID)
}

func (r *repo) GetUnlinkedClientByEmail(ctx context.Context, email string) (*client.Client, error) {
	return r.findClient(ctx, `SELECT c.* FROM clients c
		WHERE c.user_id IS NULL AND EXISTS (
			SELECT 1 FROM client_contacts cc
			WHERE cc.client_id = c.id AND cc.kind = ? AND cc.value = ?)
		ORDER BY c.created_at, c.id`,
		contactEmail, email)
}

func (r *repo) CreateClient(ctx context.Context, cli *client.Client) (*client.Client, error) {
	if cli.UserID != "" {
		if err := sqldb.CheckID(cli.UserID); err != nil {
			return nil, err
		}
	}
	row := clientRow{
		UserID:             sqldb.NullString(cli.UserID),
		Name:               cli.Name,
		Notes:              cli.Notes,
		WholesaleAsDefault: cli.WholesaleAsDefault,
		CreatedAt:          sqldb.T(cli.CreatedAt),
	}
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.Insert(ctx, r.db, "clients", &row); err != nil {
			return err
		}
		if err := r.saveContacts(ctx, row.ID, cli.ContactInfo); err != nil {
			return err
		}
		return r.saveAddresses(ctx, row.ID, cli.Addresses)
	})
	if err != nil {
		return nil, err
	}
	return r.GetClientByID(ctx, row.ID)
}

func (r *repo) saveContacts(ctx context.Context, id string, ci client.ContactInfo) error {
	return sqldb.ReplaceChildren(ctx, r.db, "client_contacts", "client_id", id, contactsFromDomain(ci))
}

func (r *repo) saveAddresses(ctx context.Context, id string, addrs []client.Address) error {
	return sqldb.ReplaceChildren(ctx, r.db, "client_addresses", "client_id", id, addressesFromDomain(addrs))
}

// UpdateClientByID saves the client's details and contacts. Its addresses
// have their own method, and an empty UserID keeps the linked user.
func (r *repo) UpdateClientByID(ctx context.Context, id string, cli *client.Client) (*client.Client, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	if cli.UserID != "" {
		if err := sqldb.CheckID(cli.UserID); err != nil {
			return nil, err
		}
	}
	err := r.tx(ctx, func(ctx context.Context) error {
		err := sqldb.ExecOne(ctx, r.db, `UPDATE clients SET
			name = ?, notes = ?, wholesale_as_default = ?, user_id = COALESCE(?, user_id), updated_at = ?
			WHERE id = ?`,
			cli.Name, cli.Notes, cli.WholesaleAsDefault, sqldb.NullString(cli.UserID), sqldb.Now(), id)
		if err != nil {
			return err
		}
		return r.saveContacts(ctx, id, cli.ContactInfo)
	})
	if err != nil {
		return nil, err
	}
	return r.GetClientByID(ctx, id)
}

func (r *repo) LinkClientToUser(ctx context.Context, id, userID string) (*client.Client, error) {
	if err := sqldb.CheckID(userID); err != nil {
		return nil, err
	}
	return r.setClient(ctx, id, `user_id = ?`, userID)
}

func (r *repo) UpdateClientName(ctx context.Context, id, name string) (*client.Client, error) {
	return r.setClient(ctx, id, `name = ?`, name)
}

func (r *repo) SetClientAddresses(ctx context.Context, id string, addrs []client.Address) (*client.Client, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.ExecOne(ctx, r.db, `UPDATE clients SET updated_at = ? WHERE id = ?`, sqldb.Now(), id); err != nil {
			return err
		}
		return r.saveAddresses(ctx, id, addrs)
	})
	if err != nil {
		return nil, err
	}
	return r.GetClientByID(ctx, id)
}

func (r *repo) setClient(ctx context.Context, id, set string, args ...any) (*client.Client, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	args = append(args, sqldb.Now(), id)
	if err := sqldb.ExecOne(ctx, r.db, `UPDATE clients SET `+set+`, updated_at = ? WHERE id = ?`, args...); err != nil {
		return nil, err
	}
	return r.GetClientByID(ctx, id)
}
