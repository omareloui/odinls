# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Phryx (`phryx`, Leather Atelier) is a server-rendered Go web app for running a
leather crafting business: clients, products, orders, materials, suppliers, and
users/craftsmen, with JWT auth. UI is Templ + HTMX + Tailwind. `GOALS.md` holds
the roadmap and known bugs (e.g. order updating is broken).

## Commands

```bash
docker compose --profile dev up --watch --build   # dev: phryx-dev (Air live reload) + Mailpit
pnpm install && pnpm css:dev                      # Tailwind watch (run alongside)

make build        # templ generate + css + go build -o ./tmp/main ./cmd/phryx
make start        # build and run
make watch        # Air locally (config/.air.toml; runs `go tool templ generate` pre-build)
make templ        # go tool templ generate
make mocks        # mockery (separate install; not a go tool)

go test -v ./...                                         # all tests
go test -v -run TestName ./internal/application/core/order/   # single test
```

- Templ is pinned as a Go tool in `go.mod`; always use `go tool templ`, never a
  global `templ`. Never hand-edit `*_templ.go`.
- Tests use testify + mockery mocks (`core/<domain>/mocks`, mockery v3 config
  in `.mockery.yaml`; regenerate with `make mocks` after changing a
  Service/Repository interface).
- `make test-cov` writes `coverage.txt`.
- There is no seeder (removed in `7a477a9`); roles are enums in
  `core/user/enum.go`.
- `cmd/calc` is an interactive (charmbracelet/huh) product price calculator.

## Architecture

Request flow: `router` → middleware → `handler` → `Application.<X>Service` →
`<X>Repository` (SQL, SQLite today) → back to handler, which returns a Templ component.

### Domains (`internal/application/core/<domain>/`)

Each domain (cart, client, counter, customrequest, material, order, payment,
product, settings, shipping, supplier, user) holds:
`model.go` (structs with `json`, `formfield`, `validate`, and sanitizer tags;
no storage tags), `service.go`
(the `<X>Service` interface), `repository.go` (the `<X>Repository` interface),
`logic.go` (service implementation), optionally `enums.go` / `opts.go`.

Service conventions (see `core/supplier/logic.go`):

- Every method takes `ctx context.Context` first (handlers pass
  `r.Context()`; it carries the transaction), then `*jwtadapter.AccessClaims`. **Authorization lives in
  the service layer**, e.g. `claims.Role.IsAdmin()`, `IsModerator()`,
  `claims.IsCraftsman()`, `claims.IsStaff()` (moderator+ or craftsman); return
  `errs.ErrForbidden` on failure. Staff reads use `IsStaff()`; order/product/
  client writes allow admins or craftsmen; material/supplier writes are admin
  only. `user` can't import `jwtadapter` (cycle), so its service takes a
  `user.Actor` (implemented by `*AccessClaims`; use `actorFromClaims` in
  handlers).
- Writes go: `sanitizer.SanitizeStruct` → `validator.Validate` → repo call,
  with the reads that feed the write, inside `s.tx.WithinTx` /
  `interfaces.InTx(ctx, s.tx, …)` (`interfaces.Transactor`; nested calls join
  the outer tx, handlers wrap multi-service writes in `h.withinTx`). Never hold
  a tx over gateway/SMTP calls, file I/O or bcrypt: do those before, or split
  tx → call → tx. Work that must wait for the commit goes in
  `s.tx.AfterCommit`. Unit tests use `interfaces/txtest.Tx`.
- `counter` service supplies auto-incrementing refs for products and orders;
  `OrderService` depends on `ProductService` and `CounterService`;
  `ProductService` uses `ClientService` to resolve wholesale pricing.
- Storefront reads go through `ProductService.GetPublished*`, which work with
  nil claims and return `product.PublicProduct` DTOs (no costs, materials,
  hidden variants, or wholesale prices unless the viewer is a wholesale
  client). Never hand staff `Product`s to public views.
- Customer accounts (`/account/*`, `rt.protected`) act only on the claims'
  own user/client. `ClientService.EnsureClientForUser`/`SyncClientName` and
  `UserService.SignInWithOAuth` are system-level (no claims): only pass them
  users/identities from the DB or the OAuth provider, never request input.
  `UserService.CreateUser` is public sign-up and always yields a
  `NoAuthority`, non-craftsman, unverified user. Staff-created clients are
  linked to accounts by verified email only; Google identities link to
  existing users only when that user's email is verified.
- Storefront checkout: `cart` (one per user, variant + qty, never prices)
  resolves lines through `ProductService.ResolveLines`;
  `OrderService.PlaceStorefrontOrder` re-checks the cart, prices shipping via
  `ShippingService.Quote` (per-governorate zones at `/dashboard/shipping`, or
  atelier pickup), reserves in-stock units with `ProductService.ReserveStock`
  (conditional decrement; the reservation, order number, order and cart
  clear share one transaction, so a failure rolls them all back),
  and is idempotent on the checkout token. `ReserveStock`/`ReleaseStock` and
  `CounterService.NextOrderNumber` are system-level (no claims). Customers
  read their orders with `GetMyOrders`/`GetMyOrderByRef` (others' orders are
  not found). Payment proofs go to the private `FileStore`
  (`PRIVATE_UPLOAD_DIR`), never `/uploads`; they're streamed by
  `GetAccountOrderProof`/`GetOrderProof` (`rt.file` routes).
- Personalization (`core/product/personalization.go`): `Product.Personalization`
  fields (TEXT/SELECT, max len, required, surcharge), edited on the product
  form (`pz_<field>-<idx>`), filled on the product page (`p_<key>`). Cart
  lines are keyed by `cart.LineKey` (variant + digest of the values), so
  `/cart/items/{key}`. `ResolveLines` checks values (`LinePersonalization`
  issue), adds the surcharge to `UnitPrice` and raises the line's deposit to
  `CUSTOM_MIN_DEPOSIT_PERCENT` (`product.WithCustomMinDeposit`, via
  `application.Options`); order snapshots keep `Personalization` + `Surcharge`.
- Custom requests (`core/customrequest`): customers file a request
  (`/custom`, category, description, budget, wanted-by date, up to 5
  reference images in the private `FileStore` under `requests/<ref>/`, streamed
  by `GetAccountRequestImage`/`GetRequestImage`), staff quote it at
  `/dashboard/requests/{id}` (price, deposit ≥ `CUSTOM_MIN_DEPOSIT_PERCENT`, lead
  time, valid until) and both sides talk in a message thread (append-only `custom_request_messages` rows).
  Quotes past `ValidUntil` become `EXPIRED` lazily on read; staff can re-quote.
  Accepting at `/account/requests/{ref}` calls `OrderService.PlaceCustomOrder`
  (system flow, idempotent on the `custom-request:<id>` checkout token): a
  `CUSTOM_REQUEST` order with one `Snapshot.Custom` item (no product/variant),
  the quoted deposit and the customer's shipping choice, then the usual deposit
  proof flow. Status changes use optimistic concurrency
  (`UpdateRequest(r, prevUpdatedAt)` → `ErrConflict`). Events: `Submitted`,
  `Quoted`, `MessagePosted`, `Closed`, `Accepted` (no email; `order.Placed`
  covers it).
- Order tracking (`core/order/tracking.go`): every status change goes
  through `Order.setStatus` (appends `StatusHistory`, stamps timeline dates,
  `IN_PROGRESS` sets `MaterialsCommittedAt`). Cancels (customer
  `CancelMyOrder` while `CustomerCanCancel`, staff `CancelOrder` or the edit
  form) share `Order.cancel`: paid deposit → `REFUND_PENDING` (or `FORFEITED`
  once materials are committed), unpaid → `NONE`, and items with
  `Snapshot.StockReserved` give their units back via `ReleaseStock` after
  the save. Canceled orders can't be reopened. Item progress: admins or the
  assigned craftsman (`UpdateItemProgress`); craftsman assignment is admin
  only; craftsmen see their pieces at `/dashboard/my-work`.
- Events + email (`core/events`, `internal/notifications`): services publish
  typed events once the write commits (`events.AfterCommit`; dropped on
  rollback) (`order.Placed`, `ProofUploaded`,
  `DepositReceived`, `DepositRejected`, `StatusChanged`, `Canceled`,
  `RefundRecorded`; `user.VerificationRequested`, `PasswordResetRequested`)
  on `Application.Events` (a sync `events.Bus`; nil publisher → `events.Nop`).
  `main` subscribes `notifications.Dispatcher.Handle`, which renders the
  emails (`web/views/emails`, one inline-styled layout + plain text) right
  away and sends them on a bounded worker pool with retry/backoff through the
  `interfaces.Notifier` port (`adapters/email`: stdlib SMTP, or `LogNotifier`
  when `SMTP_HOST` is empty). Sending never fails a request. Customer order
  emails go to `Order.CustomerEmail` (so staff orders usually send none);
  staff ones to `ADMIN_NOTIFY_EMAILS`. Test emission with `events.Recorder`.
- Email verification / password reset (`core/user/tokens.go`): one-time
  tokens in `user_tokens` (sha256 hash only, expired rows swept hourly by `main`, bound to the email
  they went to, 1 min cooldown, newest only). `VerifyEmail`,
  `RequestPasswordReset` (silent for unknown emails), `CheckPasswordResetToken`
  and `ResetPassword` (also verifies the email) are system-level: the token is
  the authorization. Sign-up sends a verification link; routes
  `/verify-email`, `/forgot-password`, `/reset-password`,
  `POST /account/verify-email` (resend).
- Online payments (`core/payment`, `core/order/online.go`): customers pay the
  deposit or the whole order online (`OrderPaymentPanel` / checkout
  `pay_with` + `pay_for`) through `PaymentService.StartMyPayment`, which saves
  a `PENDING` `Payment` (our id is the merchant ref) and redirects to the
  provider's hosted page (`HX-Redirect`; a pending one < 30 min old is
  reused). Providers sit behind `interfaces.PaymentGateway`
  (`adapters/payments/{paymob,fawry,stripe}`; amounts in piasters).
  `POST /webhooks/{provider}` (`rt.plain`, public) → `HandleWebhook`: the
  gateway verifies the signature (`interfaces.ErrInvalidSignature` → 400),
  amount/currency and the checkout's `SessionRef` must match; then
  `OrderService.RecordOnlinePayment` (system-level, idempotent on the payment
  id in `ReceivedAmount.PaymentID`) confirms the deposit/order (`FULL` sets
  `PaymentMethod=ONLINE`) and publishes `order.PaidOnline`. The return page
  (`/account/orders/{ref}/payments/{id}`) only polls our status, never trusts
  provider query params. Money an order can't take (canceled, already paid)
  is refunded right away. Cancels refund `Order.OnlineRefundDue()` (paid
  online, less a forfeited deposit) through the provider: `HandleEvent` on
  `order.Canceled` (async), retry at `POST /dashboard/orders/{id}/refunds/online`;
  refunds land as `Refund{Method: ONLINE}` via `RecordOnlineRefund` (staff
  can't record those by hand). Manual deposit confirms also save a
  `Payment{Provider: MANUAL}`. Work per order is serialized by an in-process
  keyed mutex (single instance). The staff edit form never touches online
  `ReceivedAmounts`.
- `settings` holds the single store-settings doc (contact, socials, site URL,
  pickup toggle, InstaPay/Vodafone Cash details),
  admin-editable at `/dashboard/settings`, cached in the service and injected
  into every page's context by `Handler.StoreContext`; views read it with
  `settings.FromContext(ctx)`.

Wiring is in `core/application.go`; `cmd/phryx/main.go` opens the database
(`sqlite.Open`, which runs the migrations), passes the `*sqldb.DB` as both
the SQL repository's DB and the app's `Transactor`, runs an hourly sweeper of
expired `user_tokens`, and builds
the formmap validator (registers custom `not_blank` and
`alphanum_with_underscore` validators), and the conform sanitizer.

### Repositories

`internal/repositories/repository.go` defines a composite `Repository` that
embeds every domain's repository interface; `internal/repositories/sql/`
implements it on one struct over `sqldb.DB`.

- `sql/sqldb`: the engine-agnostic layer (`database/sql` + sqlx). `DB.Q(ctx)`
  is the tx in ctx or the pool; `WithinTx` (nested calls join, retries
  `Dialect.Retryable` errors), `AfterCommit`. Generic helpers `Get[T]`,
  `Select[T]`, `Exec`, `ExecOne` (0 rows → not found), `Insert`,
  `UpdateByID`, `ReplaceChildren` + `Attach` (child tables), `In`, `Where`,
  `JSON[T]` columns, `Norm`/`Now`/`T` (UTC, microseconds), `NullTime`,
  `NullString`, `CheckID`. Write SQL with `?`; it's rebound per dialect.
  Errors map through `Dialect.MapError` (unique → `ErrDocumentAlreadyExists`,
  FK → `ErrInvalidID`, no rows → `ErrDocumentNotFound`).
- `sql/sqlite`: the SQLite `Dialect` (modernc.org/sqlite, cgo-free; WAL,
  `BEGIN IMMEDIATE`, FTS5 product search) and `Open`/`Migrate`.
- `sql/migrations/<dialect>/`: goose SQL migrations, embedded and run on
  start. Add a new numbered file; never edit an applied one. Postgres later is
  a new dialect plus `migrations/postgres/`.
- Repos scan into private `<x>Row` structs (`db` tags) and convert with
  `toDomain()`; nested data that's queried or appended lives in child
  tables, whole-blob data in `JSON[T]` columns. Ids are ULIDs (`internal/ids`).
- Integration tests run on a fresh migrated file DB (`newTestRepo`).

### Adapters

`internal/adapters/`: `email` (`interfaces.Notifier`), `jwt`, `storage/local` (implements `interfaces.Storage`,
files served at `/uploads/` with immutable caching — keys are content-hashed),
`payments/{paymob,fawry,stripe}` (`interfaces.PaymentGateway`: hosted
checkout, signed webhooks, refunds; Paymob Intention API + HMAC-SHA512
callbacks, Fawry express checkout + SHA-256 V2 notifications, Stripe Checkout
Sessions over raw HTTP + `Stripe-Signature`), `oauth` (Google sign-in, authorization code + PKCE; the handler's
`OAuthProvider` port, nil when unconfigured), `imageproc` (implements `interfaces.ImageProcessor`: sniffs JPEG/PNG/WebP,
resizes to `product.ImageSizes`, encodes WebP via cgo-free `gen2brain/webp`).

### HTTP layer

- Handler methods have signature
  `func(w, r) (templ.Component, error)` (`handler.HandlerMethod`), and every one
  must be declared in the `Handler` interface in `handler/handler.go`.
- `router/processor.go` turns that into an `http.Handler`: an error is mapped to
  a status via `errs.RespError` (anything else → 500); a non-nil component is
  rendered even on error (used to re-render forms with validation errors).
- Build return values with `api/responder` (`OK`, `Created`, `Error`,
  `RedirectHX`, `WithComponent`, `WithComponentIfValidationErr`,
  `WithOOBComponent` for HTMX out-of-band swaps).
- Request bodies are parsed with `former.Populate(r, &model)` (needs
  `formfield` tags; can't do indexed lists). Forms with indexed lists
  (`item_<field>-<idx>`, `variant_<field>-<idx>`) use hand-written parsers:
  `parseOrderForm`, `populateProductForm`. Service errors are mapped back into a
  `views.<X>FormData` with `h.fm.MapToForm` (formmap), which matches by **Go
  field name**, so FormData must mirror the model's field names/nesting. Alpine
  forms read `field.value`, so list FormData types implement `MarshalJSON`
  (`views/formjson.go`, `toAlpineInput`).
- Routes in `router/router.go` use a `routes` value: `rt.pub()` = public,
  `rt.protected()` adds `middleware.Protected`, `rt.staff()` adds
  `middleware.Staff`, `rt.plain()` for non-HTML `http.HandlerFunc`s (sitemap,
  robots), `rt.file(h, guards...)` for non-HTML responses behind auth
  (private files). All wrap with CorrelationID → RequestLogger → Recoverer →
  StoreContext (→ Auth). Static files served from `web/public`.
- Public pages use `storefrontLayout(claims, views.PageMeta{...})` (title,
  description, canonical `Path`, OG image); `publicLayout` is the noindex
  variant for auth/error pages. Catalog filters and variant pickers swap with
  `hx-get` + `hx-select` of the full page and `hx-push-url`.
- Use `logger.FromCtx(ctx)` (zap, carries correlation ID) for logging.

### Adding a new domain

Touch: `core/<domain>/` files, `repositories/repository.go` (embed interface),
a migration in `repositories/sql/migrations/sqlite/`,
`repositories/sql/<domain>.go` (+ `_test.go`), `core/application.go`, `handler/handler.go`
interface + `handler/<domain>.go`, `router/router.go`, `web/views/<domain>.templ`,
and `.mockery.yaml`.

## Configuration

Env vars (see `.env.example`; `.env` is optional when vars come from the
environment): `PORT`, `TOKEN_SECRET`; optional `DB_DRIVER` (default `sqlite`,
the only one), `DATA_SOURCE` (the SQLite file, default `./data/phryx.db`, a
Docker volume; its directory is created on start; an unset `DATA_SOURCE` renames
a leftover `./data/odinls.db` once), `DB_QUERY_TIMEOUT` (seconds
per statement/transaction, default 15, 0 = none),
`UPLOAD_DIR` (default `./uploads`, a Docker volume), `PRIVATE_UPLOAD_DIR` (default
`./private-uploads`, a Docker volume, never served), `UPLOAD_MAX_MB` (default 10),
`PUBLIC_BASE_URL` and `GOOGLE_CLIENT_ID`/`GOOGLE_CLIENT_SECRET` (Google sign-in is
off unless all three are set; callback `/auth/google/callback`), `SMTP_HOST`,
`SMTP_PORT` (default 587; 465 = implicit TLS), `SMTP_USER`, `SMTP_PASSWORD`,
`MAIL_FROM`, `ADMIN_NOTIFY_EMAILS` (comma list), `CUSTOM_MIN_DEPOSIT_PERCENT`
(default 50; least deposit of personalized/custom pieces), `PAYMENTS_ENABLED`
(comma list of `paymob,fawry,stripe`; each also needs its keys:
`PAYMOB_SECRET_KEY`/`PAYMOB_PUBLIC_KEY`/`PAYMOB_HMAC_SECRET`/`PAYMOB_INTEGRATION_IDS`
(+ optional `PAYMOB_BASE_URL`), `FAWRY_MERCHANT_CODE`/`FAWRY_SECURE_KEY`,
`STRIPE_SECRET_KEY`/`STRIPE_WEBHOOK_SECRET`), `PAYMENTS_SANDBOX` (`true`: Fawry
staging + test-mode notes). Payments need the site URL or `PUBLIC_BASE_URL`. Email links use the store
settings' site URL, else `PUBLIC_BASE_URL`. The dev compose profile runs Mailpit
(UI `http://localhost:8025`) and points SMTP at it by default.
Parsed in `config/config.go`. Tailwind config is `config/.tailwind.config.js`;
CSS source `web/assets/styles/main.css` → `web/public/styles/main.css`.

## Conventions

- Commits use Conventional Commits with a domain scope, e.g.
  `feat(materials): ...`, `fix(supplier): ...`, `chore(core): ...`.
- Go 1.26+ (Docker images use 1.27).
