package sql

import (
	"context"
	stdsql "database/sql"
	"time"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type orderRow struct {
	ID                   string                      `db:"id"`
	Ref                  string                      `db:"ref"`
	Number               uint                        `db:"number"`
	ClientID             string                      `db:"client_id"`
	CustomerName         string                      `db:"customer_name"`
	CustomerEmail        string                      `db:"customer_email"`
	CustomerPhone        string                      `db:"customer_phone"`
	Status               order.StatusEnum            `db:"status"`
	Note                 string                      `db:"note"`
	Source               order.SourceEnum            `db:"source"`
	CustomRequestRef     string                      `db:"custom_request_ref"`
	PaymentMethod        order.PaymentMethodEnum     `db:"payment_method"`
	ShippingMethod       shipping.Method             `db:"shipping_method"`
	ShippingAddress      sqldb.JSON[*client.Address] `db:"shipping_address"`
	ShippingDays         int                         `db:"shipping_days"`
	DepositPercent       float64                     `db:"deposit_percent"`
	DepositAmount        float64                     `db:"deposit_amount"`
	DepositStatus        order.DepositStatusEnum     `db:"deposit_status"`
	DepositRejectionNote string                      `db:"deposit_rejection_note"`
	CheckoutToken        stdsql.NullString           `db:"checkout_token"`
	CanceledBy           order.CanceledByEnum        `db:"canceled_by"`
	MaterialsCommittedAt sqldb.Time                  `db:"materials_committed_at"`
	IssuanceDate         sqldb.Time                  `db:"issuance_date"`
	ScheduledDate        sqldb.Time                  `db:"scheduled_date"`
	DoneOn               sqldb.Time                  `db:"done_on"`
	ShippedOn            sqldb.Time                  `db:"shipped_on"`
	ResolvedOn           sqldb.Time                  `db:"resolved_on"`
	DueDate              sqldb.Time                  `db:"due_date"`
	CreatedAt            sqldb.Time                  `db:"created_at"`
	UpdatedAt            sqldb.Time                  `db:"updated_at"`
}

type orderItemRow struct {
	ID              string                                     `db:"id"`
	OrderID         string                                     `db:"order_id"`
	Position        int                                        `db:"position"`
	Progress        order.ItemProgressEnum                     `db:"progress"`
	CraftsmanID     stdsql.NullString                          `db:"craftsman_id"`
	CustomPrice     float64                                    `db:"custom_price"`
	Quantity        uint16                                     `db:"quantity"`
	IsCustom        bool                                       `db:"is_custom"`
	ProductID       string                                     `db:"product_id"`
	ProductName     string                                     `db:"product_name"`
	Category        product.CategoryEnum                       `db:"category"`
	VariantID       string                                     `db:"variant_id"`
	VariantName     string                                     `db:"variant_name"`
	SKU             string                                     `db:"sku"`
	Options         sqldb.JSON[map[string]string]              `db:"options"`
	Personalization sqldb.JSON[[]product.PersonalizationValue] `db:"personalization"`
	Surcharge       float64                                    `db:"surcharge"`
	Price           float64                                    `db:"price"`
	TimeToCraft     time.Duration                              `db:"time_to_craft_ns"`
	StockReserved   bool                                       `db:"stock_reserved"`
}

type priceAddonRow struct {
	OrderID      string                   `db:"order_id"`
	Position     int                      `db:"position"`
	Kind         order.PriceAddonKindEnum `db:"kind"`
	Amount       float64                  `db:"amount"`
	IsPercentage bool                     `db:"is_percentage"`
}

type receivedAmountRow struct {
	OrderID   string            `db:"order_id"`
	Position  int               `db:"position"`
	Amount    float64           `db:"amount"`
	Date      sqldb.Time        `db:"date"`
	PaymentID stdsql.NullString `db:"payment_id"`
	Provider  string            `db:"provider"`
}

type orderRefundRow struct {
	OrderID     string                 `db:"order_id"`
	Position    int                    `db:"position"`
	Amount      float64                `db:"amount"`
	Date        sqldb.Time             `db:"date"`
	Method      order.RefundMethodEnum `db:"method"`
	Note        string                 `db:"note"`
	ByUserID    string                 `db:"by_user_id"`
	PaymentID   string                 `db:"payment_id"`
	ProviderRef stdsql.NullString      `db:"provider_ref"`
}

type statusChangeRow struct {
	OrderID  string           `db:"order_id"`
	Position int              `db:"position"`
	Status   order.StatusEnum `db:"status"`
	At       sqldb.Time       `db:"at"`
	ByUserID string           `db:"by_user_id"`
	Note     string           `db:"note"`
}

type proofRow struct {
	ID          string     `db:"id"`
	OrderID     string     `db:"order_id"`
	FileKey     string     `db:"file_key"`
	ContentType string     `db:"content_type"`
	Note        string     `db:"note"`
	UploadedAt  sqldb.Time `db:"uploaded_at"`
}

func orderFromDomain(o *order.Order) orderRow {
	return orderRow{
		ID:                   o.ID,
		Ref:                  o.Ref,
		Number:               o.Number,
		ClientID:             o.ClientID,
		CustomerName:         o.CustomerName,
		CustomerEmail:        o.CustomerEmail,
		CustomerPhone:        o.CustomerPhone,
		Status:               o.Status,
		Note:                 o.Note,
		Source:               o.Source,
		CustomRequestRef:     o.CustomRequestRef,
		PaymentMethod:        o.PaymentMethod,
		ShippingMethod:       o.ShippingMethod,
		ShippingAddress:      sqldb.NewJSON(o.ShippingAddress),
		ShippingDays:         o.ShippingDays,
		DepositPercent:       o.Deposit.Percent,
		DepositAmount:        o.Deposit.Amount,
		DepositStatus:        o.Deposit.Status,
		DepositRejectionNote: o.Deposit.RejectionNote,
		CheckoutToken:        sqldb.NullString(o.CheckoutToken),
		CanceledBy:           o.CanceledBy,
		MaterialsCommittedAt: sqldb.T(o.MaterialsCommittedAt),
		IssuanceDate:         sqldb.T(o.Timeline.IssuanceDate),
		ScheduledDate:        sqldb.T(o.Timeline.ScheduledDate),
		DoneOn:               sqldb.T(o.Timeline.DoneOn),
		ShippedOn:            sqldb.T(o.Timeline.ShippedOn),
		ResolvedOn:           sqldb.T(o.Timeline.ResolvedOn),
		DueDate:              sqldb.T(o.Timeline.DueDate),
		CreatedAt:            sqldb.T(o.CreatedAt),
	}
}

func (row *orderRow) toDomain() order.Order {
	return order.Order{
		ID:               row.ID,
		Ref:              row.Ref,
		Number:           row.Number,
		ClientID:         row.ClientID,
		CustomerName:     row.CustomerName,
		CustomerEmail:    row.CustomerEmail,
		CustomerPhone:    row.CustomerPhone,
		Status:           row.Status,
		Note:             row.Note,
		Source:           row.Source,
		CustomRequestRef: row.CustomRequestRef,
		PaymentMethod:    row.PaymentMethod,
		ShippingMethod:   row.ShippingMethod,
		ShippingAddress:  row.ShippingAddress.V,
		ShippingDays:     row.ShippingDays,
		Deposit: order.Deposit{
			Percent:       row.DepositPercent,
			Amount:        row.DepositAmount,
			Status:        row.DepositStatus,
			RejectionNote: row.DepositRejectionNote,
		},
		CheckoutToken: row.CheckoutToken.String,
		Timeline: order.Timeline{
			IssuanceDate:  row.IssuanceDate.Time,
			ScheduledDate: row.ScheduledDate.Time,
			DoneOn:        row.DoneOn.Time,
			ShippedOn:     row.ShippedOn.Time,
			ResolvedOn:    row.ResolvedOn.Time,
			DueDate:       row.DueDate.Time,
		},
		MaterialsCommittedAt: row.MaterialsCommittedAt.Time,
		CanceledBy:           row.CanceledBy,
		CreatedAt:            row.CreatedAt.Time,
		UpdatedAt:            row.UpdatedAt.Time,
	}
}

func itemFromDomain(pos int, it *order.Item) orderItemRow {
	s := it.Snapshot
	return orderItemRow{
		ID:              it.ID,
		Position:        pos,
		Progress:        it.Progress,
		CraftsmanID:     sqldb.NullString(it.CraftsmanID),
		CustomPrice:     it.CustomUnitPrice,
		Quantity:        it.Quantity,
		IsCustom:        s.Custom,
		ProductID:       s.ProductID,
		ProductName:     s.ProductName,
		Category:        s.Category,
		VariantID:       s.VariantID,
		VariantName:     s.VariantName,
		SKU:             s.SKU,
		Options:         sqldb.NewJSON(s.Options),
		Personalization: sqldb.NewJSON(s.Personalization),
		Surcharge:       s.Surcharge,
		Price:           s.Price,
		TimeToCraft:     s.TimeToCraft,
		StockReserved:   s.StockReserved,
	}
}

func (row *orderItemRow) toDomain() order.Item {
	return order.Item{
		ID:              row.ID,
		Progress:        row.Progress,
		CraftsmanID:     row.CraftsmanID.String,
		CustomUnitPrice: row.CustomPrice,
		Quantity:        row.Quantity,
		Snapshot: order.ItemSnapshot{
			Custom:          row.IsCustom,
			ProductID:       row.ProductID,
			ProductName:     row.ProductName,
			Category:        row.Category,
			VariantID:       row.VariantID,
			VariantName:     row.VariantName,
			SKU:             row.SKU,
			Options:         row.Options.V,
			Personalization: row.Personalization.V,
			Surcharge:       row.Surcharge,
			Price:           row.Price,
			TimeToCraft:     row.TimeToCraft,
			StockReserved:   row.StockReserved,
		},
	}
}

// orderKey and the key funcs below let Attach stitch child rows onto orders.
func orderKey(o *order.Order) string { return o.ID }

// loadOrders turns order rows into orders: one query per child table, then
// what opts asks to populate.
func (r *repo) loadOrders(ctx context.Context, rows []orderRow, opts *order.RetrieveOpts) ([]order.Order, error) {
	out := make([]order.Order, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	orderIDs := make([]string, len(rows))
	for i := range rows {
		orderIDs[i] = rows[i].ID
		out[i] = rows[i].toDomain()
	}

	items, err := selectIn[orderItemRow](ctx, r.db,
		`SELECT * FROM order_items WHERE order_id IN (?) ORDER BY order_id, position`, orderIDs)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, items, orderKey, func(c *orderItemRow) string { return c.OrderID },
		func(o *order.Order, rows []orderItemRow) {
			o.Items = make([]order.Item, len(rows))
			for i := range rows {
				o.Items[i] = rows[i].toDomain()
			}
		})

	addons, err := selectIn[priceAddonRow](ctx, r.db,
		`SELECT * FROM order_price_addons WHERE order_id IN (?) ORDER BY order_id, position`, orderIDs)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, addons, orderKey, func(c *priceAddonRow) string { return c.OrderID },
		func(o *order.Order, rows []priceAddonRow) {
			o.PriceAddons = make([]order.PriceAddon, len(rows))
			for i, a := range rows {
				o.PriceAddons[i] = order.PriceAddon{Kind: a.Kind, Amount: a.Amount, IsPercentage: a.IsPercentage}
			}
		})

	received, err := selectIn[receivedAmountRow](ctx, r.db,
		`SELECT * FROM order_received_amounts WHERE order_id IN (?) ORDER BY order_id, position`, orderIDs)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, received, orderKey, func(c *receivedAmountRow) string { return c.OrderID },
		func(o *order.Order, rows []receivedAmountRow) {
			for _, a := range rows {
				o.ReceivedAmounts = append(o.ReceivedAmounts, order.ReceivedAmount{
					Amount: a.Amount, Date: a.Date.Time, PaymentID: a.PaymentID.String, Provider: a.Provider,
				})
			}
		})

	refunds, err := selectIn[orderRefundRow](ctx, r.db,
		`SELECT * FROM order_refunds WHERE order_id IN (?) ORDER BY order_id, position`, orderIDs)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, refunds, orderKey, func(c *orderRefundRow) string { return c.OrderID },
		func(o *order.Order, rows []orderRefundRow) {
			for _, rf := range rows {
				o.Refunds = append(o.Refunds, order.Refund{
					Amount: rf.Amount, Date: rf.Date.Time, Method: rf.Method, Note: rf.Note,
					ByUserID: rf.ByUserID, PaymentID: rf.PaymentID, ProviderRef: rf.ProviderRef.String,
				})
			}
		})

	history, err := selectIn[statusChangeRow](ctx, r.db,
		`SELECT * FROM order_status_history WHERE order_id IN (?) ORDER BY order_id, position`, orderIDs)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, history, orderKey, func(c *statusChangeRow) string { return c.OrderID },
		func(o *order.Order, rows []statusChangeRow) {
			for _, h := range rows {
				o.StatusHistory = append(o.StatusHistory, order.StatusChange{
					Status: h.Status, At: h.At.Time, ByUserID: h.ByUserID, Note: h.Note,
				})
			}
		})

	proofs, err := selectIn[proofRow](ctx, r.db,
		`SELECT * FROM order_payment_proofs WHERE order_id IN (?) ORDER BY order_id, uploaded_at, id`, orderIDs)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, proofs, orderKey, func(c *proofRow) string { return c.OrderID },
		func(o *order.Order, rows []proofRow) {
			for _, p := range rows {
				o.PaymentProofs = append(o.PaymentProofs, order.Proof{
					ID: p.ID, FileKey: p.FileKey, ContentType: p.ContentType, Note: p.Note, UploadedAt: p.UploadedAt.Time,
				})
			}
		})

	if opts != nil {
		if err := r.populateOrders(ctx, out, opts); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// populateOrders fills the orders' clients, item craftsmen and item
// products, one query (set) each.
func (r *repo) populateOrders(ctx context.Context, orders []order.Order, opts *order.RetrieveOpts) error {
	if opts.PopulateClient {
		clientIDs := make([]string, len(orders))
		for i := range orders {
			clientIDs[i] = orders[i].ClientID
		}
		clients, err := r.clientsByIDs(ctx, clientIDs)
		if err != nil {
			return err
		}
		for i := range orders {
			orders[i].Client = clients[orders[i].ClientID]
		}
	}

	if !opts.PopulateCraftsmen && !opts.PopulateItemProducts {
		return nil
	}
	var craftsmanIDs, productIDs []string
	for _, o := range orders {
		for _, it := range o.Items {
			craftsmanIDs = append(craftsmanIDs, it.CraftsmanID)
			productIDs = append(productIDs, it.Snapshot.ProductID)
		}
	}
	if opts.PopulateCraftsmen {
		users, err := r.usersByIDs(ctx, craftsmanIDs)
		if err != nil {
			return err
		}
		for i := range orders {
			for j := range orders[i].Items {
				orders[i].Items[j].Craftsman = users[orders[i].Items[j].CraftsmanID]
			}
		}
	}
	if opts.PopulateItemProducts {
		prods, err := r.productsByIDs(ctx, productIDs)
		if err != nil {
			return err
		}
		for i := range orders {
			for j := range orders[i].Items {
				orders[i].Items[j].Product = prods[orders[i].Items[j].Snapshot.ProductID]
			}
		}
	}
	return nil
}

func (r *repo) findOrders(ctx context.Context, opts *order.RetrieveOpts, q string, args ...any) ([]order.Order, error) {
	rows, err := selectIn[orderRow](ctx, r.db, q, args...)
	if err != nil {
		return nil, err
	}
	return r.loadOrders(ctx, rows, opts)
}

func (r *repo) GetOrders(ctx context.Context, options ...order.RetrieveOptsFunc) ([]order.Order, error) {
	opts := order.ParseRetrieveOpts(options...)
	w := sqldb.NewWhere()
	switch opts.Source {
	case "":
	case order.SourceStaff:
		// Orders from before sources existed have none.
		w.And(`source IN (?, '')`, order.SourceStaff)
	default:
		w.And(`source = ?`, opts.Source)
	}
	if opts.DepositStatus != "" {
		w.And(`deposit_status = ?`, opts.DepositStatus)
	}
	return r.findOrders(ctx, opts, `SELECT * FROM orders`+w.String()+` ORDER BY created_at DESC, id DESC`, w.Args()...)
}

func (r *repo) GetOrderByID(ctx context.Context, id string, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return first(r.findOrders(ctx, order.ParseRetrieveOpts(options...), `SELECT * FROM orders WHERE id = ?`, id))
}

func (r *repo) GetOrderByRef(ctx context.Context, ref string, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	return first(r.findOrders(ctx, order.ParseRetrieveOpts(options...), `SELECT * FROM orders WHERE ref = ?`, ref))
}

func (r *repo) GetOrderByCheckoutToken(ctx context.Context, clientID, token string) (*order.Order, error) {
	if err := sqldb.CheckID(clientID); err != nil {
		return nil, err
	}
	return first(r.findOrders(ctx, nil, `SELECT * FROM orders WHERE client_id = ? AND checkout_token = ?`, clientID, token))
}

func (r *repo) GetOrdersByClientID(ctx context.Context, clientID string) ([]order.Order, error) {
	if err := sqldb.CheckID(clientID); err != nil {
		return nil, err
	}
	return r.findOrders(ctx, nil, `SELECT * FROM orders WHERE client_id = ? ORDER BY created_at DESC, id DESC`, clientID)
}

func (r *repo) GetOrdersByCraftsmanID(ctx context.Context, craftsmanID string) ([]order.Order, error) {
	if err := sqldb.CheckID(craftsmanID); err != nil {
		return nil, err
	}
	return r.findOrders(ctx, nil, `SELECT * FROM orders
		WHERE id IN (SELECT order_id FROM order_items WHERE craftsman_id = ?)
		ORDER BY created_at DESC, id DESC`, craftsmanID)
}

func (r *repo) CreateOrder(ctx context.Context, ord *order.Order, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	if err := r.checkOrderRefs(ord); err != nil {
		return nil, err
	}
	row := orderFromDomain(ord)
	row.ID = ""
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.Insert(ctx, r.db, "orders", &row); err != nil {
			return err
		}
		return r.saveOrderChildren(ctx, row.ID, ord)
	})
	if err != nil {
		return nil, err
	}
	return r.GetOrderByID(ctx, row.ID, options...)
}

func (r *repo) UpdateOrderByID(ctx context.Context, id string, ord *order.Order, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	if err := r.checkOrderRefs(ord); err != nil {
		return nil, err
	}
	row := orderFromDomain(ord)
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.UpdateByID(ctx, r.db, "orders", id, &row); err != nil {
			return err
		}
		return r.saveOrderChildren(ctx, id, ord)
	})
	if err != nil {
		return nil, err
	}
	return r.GetOrderByID(ctx, id, options...)
}

func (r *repo) checkOrderRefs(ord *order.Order) error {
	if err := sqldb.CheckID(ord.ClientID); err != nil {
		return err
	}
	for _, it := range ord.Items {
		if it.CraftsmanID != "" {
			if err := sqldb.CheckID(it.CraftsmanID); err != nil {
				return err
			}
		}
	}
	return nil
}

// saveOrderChildren replaces the order's child rows. Items keep their ids;
// new ones get one (written back to ord), so progress and craftsman
// assignments can be tracked across saves.
func (r *repo) saveOrderChildren(ctx context.Context, orderID string, ord *order.Order) error {
	items := make([]orderItemRow, len(ord.Items))
	for i := range ord.Items {
		if ord.Items[i].ID == "" {
			ord.Items[i].ID = ids.New()
		}
		items[i] = itemFromDomain(i, &ord.Items[i])
	}
	if err := sqldb.ReplaceChildren(ctx, r.db, "order_items", "order_id", orderID, items); err != nil {
		return err
	}

	addons := make([]priceAddonRow, len(ord.PriceAddons))
	for i, a := range ord.PriceAddons {
		addons[i] = priceAddonRow{Position: i, Kind: a.Kind, Amount: a.Amount, IsPercentage: a.IsPercentage}
	}
	if err := sqldb.ReplaceChildren(ctx, r.db, "order_price_addons", "order_id", orderID, addons); err != nil {
		return err
	}

	received := make([]receivedAmountRow, len(ord.ReceivedAmounts))
	for i, a := range ord.ReceivedAmounts {
		received[i] = receivedAmountRow{
			Position: i, Amount: a.Amount, Date: sqldb.T(a.Date),
			PaymentID: sqldb.NullString(a.PaymentID), Provider: a.Provider,
		}
	}
	if err := sqldb.ReplaceChildren(ctx, r.db, "order_received_amounts", "order_id", orderID, received); err != nil {
		return err
	}

	refunds := make([]orderRefundRow, len(ord.Refunds))
	for i, rf := range ord.Refunds {
		refunds[i] = orderRefundRow{
			Position: i, Amount: rf.Amount, Date: sqldb.T(rf.Date), Method: rf.Method, Note: rf.Note,
			ByUserID: rf.ByUserID, PaymentID: rf.PaymentID, ProviderRef: sqldb.NullString(rf.ProviderRef),
		}
	}
	if err := sqldb.ReplaceChildren(ctx, r.db, "order_refunds", "order_id", orderID, refunds); err != nil {
		return err
	}

	history := make([]statusChangeRow, len(ord.StatusHistory))
	for i, h := range ord.StatusHistory {
		history[i] = statusChangeRow{Position: i, Status: h.Status, At: sqldb.T(h.At), ByUserID: h.ByUserID, Note: h.Note}
	}
	if err := sqldb.ReplaceChildren(ctx, r.db, "order_status_history", "order_id", orderID, history); err != nil {
		return err
	}

	proofs := make([]proofRow, len(ord.PaymentProofs))
	for i, p := range ord.PaymentProofs {
		proofs[i] = proofRow{ID: p.ID, FileKey: p.FileKey, ContentType: p.ContentType, Note: p.Note, UploadedAt: sqldb.T(p.UploadedAt)}
	}
	return sqldb.ReplaceChildren(ctx, r.db, "order_payment_proofs", "order_id", orderID, proofs)
}
