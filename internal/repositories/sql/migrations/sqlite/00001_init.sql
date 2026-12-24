-- Initial schema. Conventions:
--   * ids are ULIDs in TEXT PRIMARY KEY columns
--   * owned children cascade on delete
--   * TIMESTAMP columns hold UTC times truncated to microseconds; NULL = unset
--   * booleans are INTEGER 0/1
--   * JSON columns are TEXT read and written whole through sqldb.JSON[T]

-- +goose Up

-- Users ----------------------------------------------------------------------

CREATE TABLE users (
    id             TEXT PRIMARY KEY,
    username       TEXT NOT NULL UNIQUE,
    email          TEXT NOT NULL UNIQUE,
    password_hash  TEXT NOT NULL DEFAULT '',
    first_name     TEXT NOT NULL DEFAULT '',
    last_name      TEXT NOT NULL DEFAULT '',
    phone          TEXT NOT NULL DEFAULT '',
    role           INTEGER NOT NULL DEFAULT 0,
    email_verified INTEGER NOT NULL DEFAULT 0,
    picture_url    TEXT NOT NULL DEFAULT '',
    oauth_provider TEXT,
    oauth_id       TEXT,
    created_at     TIMESTAMP NOT NULL,
    updated_at     TIMESTAMP NOT NULL
);
CREATE UNIQUE INDEX users_oauth_uq ON users (oauth_provider, oauth_id) WHERE oauth_id IS NOT NULL;

-- A row means the user is a craftsman.
CREATE TABLE craftsmen (
    user_id     TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    hourly_rate REAL NOT NULL DEFAULT 0
);

-- One-time tokens (email verification, password reset); only the sha256
-- hash is stored. Reads filter on expires_at; a sweeper deletes old rows.
CREATE TABLE user_tokens (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    hash       TEXT NOT NULL,
    email      TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL,
    UNIQUE (kind, hash)
);
CREATE INDEX user_tokens_user_idx ON user_tokens (user_id, kind, created_at);
CREATE INDEX user_tokens_expires_idx ON user_tokens (expires_at);

-- Clients --------------------------------------------------------------------

CREATE TABLE clients (
    id                   TEXT PRIMARY KEY,
    user_id              TEXT REFERENCES users (id) ON DELETE SET NULL,
    name                 TEXT NOT NULL UNIQUE,
    notes                TEXT NOT NULL DEFAULT '',
    wholesale_as_default INTEGER NOT NULL DEFAULT 0,
    created_at           TIMESTAMP NOT NULL,
    updated_at           TIMESTAMP NOT NULL
);
-- One client per user account.
CREATE UNIQUE INDEX clients_user_uq ON clients (user_id) WHERE user_id IS NOT NULL;

CREATE TABLE client_contacts (
    client_id TEXT NOT NULL REFERENCES clients (id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('PHONE', 'EMAIL', 'LINK', 'LOCATION')),
    label     TEXT NOT NULL,
    value     TEXT NOT NULL,
    position  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (client_id, kind, label)
);
CREATE INDEX client_contacts_value_idx ON client_contacts (kind, value);

CREATE TABLE client_addresses (
    id          TEXT PRIMARY KEY,
    client_id   TEXT NOT NULL REFERENCES clients (id) ON DELETE CASCADE,
    label       TEXT NOT NULL DEFAULT '',
    governorate TEXT NOT NULL,
    city        TEXT NOT NULL,
    street      TEXT NOT NULL,
    building    TEXT NOT NULL DEFAULT '',
    notes       TEXT NOT NULL DEFAULT '',
    phone       TEXT NOT NULL,
    is_default  INTEGER NOT NULL DEFAULT 0,
    position    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX client_addresses_client_idx ON client_addresses (client_id, position);
CREATE UNIQUE INDEX client_addresses_default_uq ON client_addresses (client_id) WHERE is_default = 1;

-- Inventory ------------------------------------------------------------------

CREATE TABLE suppliers (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    location   TEXT NOT NULL DEFAULT '',
    tags       TEXT NOT NULL DEFAULT '[]', -- JSON []string
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE materials (
    id                TEXT PRIMARY KEY,
    name              TEXT NOT NULL UNIQUE,
    description       TEXT NOT NULL DEFAULT '',
    category          TEXT NOT NULL DEFAULT '',
    unit              TEXT NOT NULL,
    price_per_unit    REAL NOT NULL DEFAULT 0,
    quantity_on_hand  REAL NOT NULL DEFAULT 0,
    reorder_level     REAL NOT NULL DEFAULT 0,
    reorder_quantity  REAL NOT NULL DEFAULT 0,
    tags              TEXT NOT NULL DEFAULT '[]', -- JSON []string
    supplier_id       TEXT REFERENCES suppliers (id) ON DELETE SET NULL,
    last_price_update TIMESTAMP,
    created_at        TIMESTAMP NOT NULL,
    updated_at        TIMESTAMP NOT NULL
);
CREATE INDEX materials_supplier_idx ON materials (supplier_id);

-- Store ----------------------------------------------------------------------

-- Names: 'order', 'product:<CATEGORY>'. Bumped with
-- INSERT ... ON CONFLICT (name) DO UPDATE SET value = value + 1 RETURNING value
-- in the same transaction as the row that uses it, so there are no gaps.
CREATE TABLE counters (
    name  TEXT PRIMARY KEY,
    value INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE store_settings (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    whatsapp       TEXT NOT NULL DEFAULT '',
    email          TEXT NOT NULL DEFAULT '',
    instagram      TEXT NOT NULL DEFAULT '',
    facebook       TEXT NOT NULL DEFAULT '',
    address        TEXT NOT NULL DEFAULT '',
    maps_url       TEXT NOT NULL DEFAULT '',
    site_url       TEXT NOT NULL DEFAULT '',
    pickup_enabled INTEGER NOT NULL DEFAULT 0,
    instapay       TEXT NOT NULL DEFAULT '',
    vodafone_cash  TEXT NOT NULL DEFAULT '',
    updated_at     TIMESTAMP
);

CREATE TABLE shipping_zones (
    governorate    TEXT PRIMARY KEY,
    fee            REAL NOT NULL DEFAULT 0,
    enabled        INTEGER NOT NULL DEFAULT 0,
    estimated_days INTEGER NOT NULL DEFAULT 0,
    updated_at     TIMESTAMP
);

-- Catalog --------------------------------------------------------------------

CREATE TABLE products (
    id              TEXT PRIMARY KEY,
    number          INTEGER NOT NULL DEFAULT 0,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    category        TEXT NOT NULL,
    slug            TEXT NOT NULL UNIQUE,
    published       INTEGER NOT NULL DEFAULT 0,
    featured        INTEGER NOT NULL DEFAULT 0,
    deposit_percent REAL NOT NULL DEFAULT 0,
    images          TEXT NOT NULL DEFAULT '[]', -- JSON []product.Image
    personalization TEXT NOT NULL DEFAULT '[]', -- JSON []product.PersonalizationField
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);
CREATE INDEX products_published_idx ON products (published, category);
CREATE INDEX products_category_idx ON products (category, number);

-- Old slugs keep resolving (redirect) and can't be taken by other products.
CREATE TABLE product_slug_history (
    slug       TEXT PRIMARY KEY,
    product_id TEXT NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX product_slug_history_product_idx ON product_slug_history (product_id);

CREATE TABLE product_variants (
    id               TEXT PRIMARY KEY,
    product_id       TEXT NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    position         INTEGER NOT NULL DEFAULT 0,
    suffix           TEXT NOT NULL,
    name             TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    options          TEXT NOT NULL DEFAULT '{}', -- JSON map[string]string
    price            REAL NOT NULL DEFAULT 0,
    wholesale_price  REAL NOT NULL DEFAULT 0,
    time_to_craft_ns INTEGER NOT NULL DEFAULT 0,
    hidden           INTEGER NOT NULL DEFAULT 0,
    stock_mode       TEXT NOT NULL DEFAULT '',
    stock_qty        INTEGER NOT NULL DEFAULT 0 CHECK (stock_qty >= 0),
    images           TEXT NOT NULL DEFAULT '[]' -- JSON []product.Image
);
CREATE INDEX product_variants_product_idx ON product_variants (product_id, position);

-- Materials used by a variant. A material still in use can't be deleted out
-- from under product costs (NO ACTION rather than RESTRICT, so it fails as
-- a foreign key error).
CREATE TABLE variant_materials (
    variant_id  TEXT NOT NULL REFERENCES product_variants (id) ON DELETE CASCADE,
    material_id TEXT NOT NULL REFERENCES materials (id),
    quantity    REAL NOT NULL DEFAULT 0,
    position    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (variant_id, material_id)
);
CREATE INDEX variant_materials_material_idx ON variant_materials (material_id);

-- Full-text search on products. A regular FTS5 table keyed by product_id
-- rather than external content on products.rowid: products has a TEXT
-- primary key, so its implicit rowid isn't stable across VACUUM.
CREATE VIRTUAL TABLE products_fts USING fts5 (
    product_id UNINDEXED,
    name,
    description,
    tokenize = 'unicode61 remove_diacritics 2'
);

-- +goose StatementBegin
CREATE TRIGGER products_fts_ai AFTER INSERT ON products BEGIN
    INSERT INTO products_fts (product_id, name, description)
    VALUES (new.id, new.name, new.description);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER products_fts_ad AFTER DELETE ON products BEGIN
    DELETE FROM products_fts WHERE product_id = old.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER products_fts_au AFTER UPDATE OF id, name, description ON products BEGIN
    DELETE FROM products_fts WHERE product_id = old.id;
    INSERT INTO products_fts (product_id, name, description)
    VALUES (new.id, new.name, new.description);
END;
-- +goose StatementEnd

-- Orders ---------------------------------------------------------------------

CREATE TABLE orders (
    id                     TEXT PRIMARY KEY,
    ref                    TEXT NOT NULL UNIQUE,
    number                 INTEGER NOT NULL DEFAULT 0,
    client_id              TEXT NOT NULL REFERENCES clients (id),
    customer_name          TEXT NOT NULL DEFAULT '',
    customer_email         TEXT NOT NULL DEFAULT '',
    customer_phone         TEXT NOT NULL DEFAULT '',
    status                 TEXT NOT NULL,
    note                   TEXT NOT NULL DEFAULT '',
    source                 TEXT NOT NULL DEFAULT '',
    custom_request_ref     TEXT NOT NULL DEFAULT '',
    payment_method         TEXT NOT NULL DEFAULT '',
    shipping_method        TEXT NOT NULL DEFAULT '',
    shipping_address       TEXT, -- JSON client.Address snapshot
    shipping_days          INTEGER NOT NULL DEFAULT 0,
    deposit_percent        REAL NOT NULL DEFAULT 0,
    deposit_amount         REAL NOT NULL DEFAULT 0,
    deposit_status         TEXT NOT NULL DEFAULT '',
    deposit_rejection_note TEXT NOT NULL DEFAULT '',
    checkout_token         TEXT,
    canceled_by            TEXT NOT NULL DEFAULT '',
    materials_committed_at TIMESTAMP,
    issuance_date          TIMESTAMP,
    scheduled_date         TIMESTAMP,
    done_on                TIMESTAMP,
    shipped_on             TIMESTAMP,
    resolved_on            TIMESTAMP,
    due_date               TIMESTAMP,
    created_at             TIMESTAMP NOT NULL,
    updated_at             TIMESTAMP NOT NULL
);
-- Storefront checkouts are idempotent on their token.
CREATE UNIQUE INDEX orders_checkout_uq ON orders (client_id, checkout_token) WHERE checkout_token IS NOT NULL;
CREATE INDEX orders_deposit_idx ON orders (source, deposit_status);
CREATE INDEX orders_client_idx ON orders (client_id, created_at);
CREATE INDEX orders_created_idx ON orders (created_at);

-- Items keep a snapshot of the product/variant at order time, so the
-- snapshot ids carry no foreign key: history outlives products.
CREATE TABLE order_items (
    id               TEXT PRIMARY KEY,
    order_id         TEXT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position         INTEGER NOT NULL DEFAULT 0,
    progress         TEXT NOT NULL DEFAULT '',
    craftsman_id     TEXT REFERENCES users (id) ON DELETE SET NULL,
    custom_price     REAL NOT NULL DEFAULT 0,
    quantity         INTEGER NOT NULL DEFAULT 1 CHECK (quantity >= 1),
    is_custom        INTEGER NOT NULL DEFAULT 0,
    product_id       TEXT NOT NULL DEFAULT '',
    product_name     TEXT NOT NULL DEFAULT '',
    category         TEXT NOT NULL DEFAULT '',
    variant_id       TEXT NOT NULL DEFAULT '',
    variant_name     TEXT NOT NULL DEFAULT '',
    sku              TEXT NOT NULL DEFAULT '',
    options          TEXT NOT NULL DEFAULT '{}', -- JSON map[string]string
    personalization  TEXT NOT NULL DEFAULT '[]', -- JSON []product.PersonalizationValue
    surcharge        REAL NOT NULL DEFAULT 0,
    price            REAL NOT NULL DEFAULT 0,
    time_to_craft_ns INTEGER NOT NULL DEFAULT 0,
    stock_reserved   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX order_items_order_idx ON order_items (order_id, position);
CREATE INDEX order_items_craftsman_idx ON order_items (craftsman_id);

CREATE TABLE order_price_addons (
    order_id      TEXT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position      INTEGER NOT NULL,
    kind          TEXT NOT NULL,
    amount        REAL NOT NULL,
    is_percentage INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (order_id, position)
);

CREATE TABLE order_received_amounts (
    order_id   TEXT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL,
    amount     REAL NOT NULL,
    date       TIMESTAMP NOT NULL,
    payment_id TEXT,
    provider   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (order_id, position)
);
-- An online payment is recorded once per order.
CREATE UNIQUE INDEX order_received_amounts_payment_uq ON order_received_amounts (order_id, payment_id) WHERE payment_id IS NOT NULL;

CREATE TABLE order_refunds (
    order_id     TEXT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL,
    amount       REAL NOT NULL,
    date         TIMESTAMP NOT NULL,
    method       TEXT NOT NULL,
    note         TEXT NOT NULL DEFAULT '',
    by_user_id   TEXT NOT NULL DEFAULT '',
    payment_id   TEXT NOT NULL DEFAULT '',
    provider_ref TEXT,
    PRIMARY KEY (order_id, position)
);
CREATE UNIQUE INDEX order_refunds_provider_uq ON order_refunds (order_id, provider_ref) WHERE provider_ref IS NOT NULL;

CREATE TABLE order_status_history (
    order_id   TEXT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL,
    status     TEXT NOT NULL,
    at         TIMESTAMP NOT NULL,
    by_user_id TEXT NOT NULL DEFAULT '',
    note       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (order_id, position)
);

CREATE TABLE order_payment_proofs (
    id           TEXT PRIMARY KEY,
    order_id     TEXT NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    file_key     TEXT NOT NULL,
    content_type TEXT NOT NULL,
    note         TEXT NOT NULL DEFAULT '',
    uploaded_at  TIMESTAMP NOT NULL
);
CREATE INDEX order_payment_proofs_order_idx ON order_payment_proofs (order_id, uploaded_at);

-- Payments -------------------------------------------------------------------

CREATE TABLE payments (
    id              TEXT PRIMARY KEY, -- also the merchant ref sent to the provider
    order_id        TEXT NOT NULL REFERENCES orders (id),
    order_ref       TEXT NOT NULL,
    provider        TEXT NOT NULL,
    purpose         TEXT NOT NULL,
    amount          REAL NOT NULL,
    currency        TEXT NOT NULL,
    status          TEXT NOT NULL,
    provider_ref    TEXT,
    session_ref     TEXT NOT NULL DEFAULT '',
    redirect_url    TEXT NOT NULL DEFAULT '',
    failure_reason  TEXT NOT NULL DEFAULT '',
    refunded_amount REAL NOT NULL DEFAULT 0,
    raw             TEXT NOT NULL DEFAULT '',
    paid_at         TIMESTAMP,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);
CREATE UNIQUE INDEX payments_provider_uq ON payments (provider, provider_ref) WHERE provider_ref IS NOT NULL;
CREATE INDEX payments_order_idx ON payments (order_id, created_at);

CREATE TABLE payment_refunds (
    payment_id   TEXT NOT NULL REFERENCES payments (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL,
    amount       REAL NOT NULL,
    provider_ref TEXT NOT NULL DEFAULT '',
    at           TIMESTAMP NOT NULL,
    PRIMARY KEY (payment_id, position)
);

-- Custom requests ------------------------------------------------------------

-- The quote is flattened; a request has one when quote_quoted_at IS NOT NULL.
CREATE TABLE custom_requests (
    id                    TEXT PRIMARY KEY,
    ref                   TEXT NOT NULL UNIQUE,
    user_id               TEXT NOT NULL REFERENCES users (id),
    client_id             TEXT NOT NULL REFERENCES clients (id),
    customer_name         TEXT NOT NULL DEFAULT '',
    customer_email        TEXT NOT NULL DEFAULT '',
    category              TEXT NOT NULL,
    description           TEXT NOT NULL,
    budget                TEXT NOT NULL DEFAULT '',
    desired_date          TIMESTAMP,
    status                TEXT NOT NULL,
    quote_price           REAL,
    quote_deposit_percent REAL,
    quote_lead_time_days  INTEGER,
    quote_note            TEXT,
    quote_valid_until     TIMESTAMP,
    quote_by              TEXT,
    quote_by_name         TEXT,
    quote_quoted_at       TIMESTAMP,
    closed_by             TEXT NOT NULL DEFAULT '',
    close_note            TEXT NOT NULL DEFAULT '',
    order_id              TEXT REFERENCES orders (id) ON DELETE SET NULL,
    order_ref             TEXT NOT NULL DEFAULT '',
    accepted_at           TIMESTAMP,
    created_at            TIMESTAMP NOT NULL,
    updated_at            TIMESTAMP NOT NULL
);
CREATE INDEX custom_requests_user_idx ON custom_requests (user_id, created_at);
CREATE INDEX custom_requests_status_idx ON custom_requests (status, created_at);

CREATE TABLE custom_request_images (
    id           TEXT PRIMARY KEY,
    request_id   TEXT NOT NULL REFERENCES custom_requests (id) ON DELETE CASCADE,
    file_key     TEXT NOT NULL,
    content_type TEXT NOT NULL,
    position     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX custom_request_images_request_idx ON custom_request_images (request_id, position);

CREATE TABLE custom_request_messages (
    id          TEXT PRIMARY KEY,
    request_id  TEXT NOT NULL REFERENCES custom_requests (id) ON DELETE CASCADE,
    author_id   TEXT NOT NULL,
    author_name TEXT NOT NULL DEFAULT '',
    from_staff  INTEGER NOT NULL DEFAULT 0,
    body        TEXT NOT NULL,
    created_at  TIMESTAMP NOT NULL
);
CREATE INDEX custom_request_messages_request_idx ON custom_request_messages (request_id, created_at);

-- Cart -----------------------------------------------------------------------

CREATE TABLE carts (
    user_id    TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    updated_at TIMESTAMP NOT NULL
);

-- variant_id has no foreign key: ResolveLines reports missing variants.
CREATE TABLE cart_items (
    user_id         TEXT NOT NULL REFERENCES carts (user_id) ON DELETE CASCADE,
    line_key        TEXT NOT NULL,
    variant_id      TEXT NOT NULL,
    personalization TEXT NOT NULL DEFAULT '{}', -- JSON map[string]string
    quantity        INTEGER NOT NULL CHECK (quantity >= 1),
    added_at        TIMESTAMP NOT NULL,
    position        INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, line_key)
);

-- +goose Down

DROP TABLE cart_items;
DROP TABLE carts;
DROP TABLE custom_request_messages;
DROP TABLE custom_request_images;
DROP TABLE custom_requests;
DROP TABLE payment_refunds;
DROP TABLE payments;
DROP TABLE order_payment_proofs;
DROP TABLE order_status_history;
DROP TABLE order_refunds;
DROP TABLE order_received_amounts;
DROP TABLE order_price_addons;
DROP TABLE order_items;
DROP TABLE orders;
DROP TRIGGER products_fts_au;
DROP TRIGGER products_fts_ad;
DROP TRIGGER products_fts_ai;
DROP TABLE products_fts;
DROP TABLE variant_materials;
DROP TABLE product_variants;
DROP TABLE product_slug_history;
DROP TABLE products;
DROP TABLE shipping_zones;
DROP TABLE store_settings;
DROP TABLE counters;
DROP TABLE materials;
DROP TABLE suppliers;
DROP TABLE client_addresses;
DROP TABLE client_contacts;
DROP TABLE clients;
DROP TABLE user_tokens;
DROP TABLE craftsmen;
DROP TABLE users;
