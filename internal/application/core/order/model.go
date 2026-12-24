package order

import (
	"fmt"
	"slices"
	"time"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/user"
)

const splitRefOnIdx = 4

type Order struct {
	ID     string `json:"id"`
	Ref    string `json:"ref"`
	Number uint   `json:"number"`

	ClientID      string `json:"client_id" validate:"required,ulid"`
	CustomerName  string `json:"customer_name,omitzero"`
	CustomerEmail string `json:"customer_email,omitzero"`
	CustomerPhone string `json:"customer_phone,omitzero"`

	Status      StatusEnum   `json:"status" validate:"required"`
	Items       []Item       `json:"items" validate:"required,min=1,dive"`
	PriceAddons []PriceAddon `json:"price_addons" validate:"dive"`

	ReceivedAmounts []ReceivedAmount `json:"received_amounts" validate:"dive"`

	Note string `json:"note"`

	// Source is where the order came from (staff when empty, for orders
	// made before sources existed).
	Source SourceEnum `json:"source,omitzero"`
	// CustomRequestRef is the custom request a CUSTOM_REQUEST order was
	// quoted in.
	CustomRequestRef string            `json:"custom_request_ref,omitzero"`
	PaymentMethod    PaymentMethodEnum `json:"payment_method,omitzero"`

	ShippingMethod shipping.Method `json:"shipping_method,omitzero"`
	// ShippingAddress is a copy of the delivery address at checkout.
	ShippingAddress *client.Address `json:"shipping_address,omitzero"`
	// ShippingDays is the courier estimate at checkout (0 = unknown).
	ShippingDays int `json:"shipping_days,omitzero"`

	Deposit       Deposit `json:"deposit"`
	PaymentProofs []Proof `json:"payment_proofs,omitzero"`

	// CheckoutToken makes placing a storefront order idempotent: a repeated
	// submit of the same checkout returns the order it already created.
	CheckoutToken string `json:"-"`

	Timeline Timeline `json:"timeline"`
	// StatusHistory records every status change, oldest first.
	StatusHistory []StatusChange `json:"status_history,omitzero"`

	// MaterialsCommittedAt is when materials were bought or cut for the
	// order (zero = not yet). Canceling after that forfeits the deposit.
	// No omitempty: staff can clear it.
	MaterialsCommittedAt time.Time `json:"materials_committed_at,omitzero"`
	// CanceledBy is who canceled the order (empty unless canceled).
	CanceledBy CanceledByEnum `json:"canceled_by,omitzero"`
	// Refunds are the deposit refunds staff paid back.
	Refunds []Refund `json:"refunds,omitzero"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	Client *client.Client `json:"client"`
}

type PriceAddon struct {
	Kind         PriceAddonKindEnum `json:"kind" validate:"required"`
	Amount       float64            `json:"amount" validate:"required,gte=1"`
	IsPercentage bool               `json:"is_percentage"`
}

type Timeline struct {
	IssuanceDate  time.Time `json:"issuance_date" validate:"required"`
	ScheduledDate time.Time `json:"scheduled_date,omitzero" validate:"omitempty,gtfield=IssuanceDate"`
	DoneOn        time.Time `json:"done_on,omitzero" validate:"omitempty,gtfield=IssuanceDate"`
	ShippedOn     time.Time `json:"shipped_on,omitzero" validate:"omitempty,gtfield=IssuanceDate"`
	ResolvedOn    time.Time `json:"resolved_on,omitzero" validate:"omitempty,gtfield=IssuanceDate"`
	DueDate       time.Time `json:"due_date,omitzero" validate:"omitempty,gtfield=IssuanceDate"`
}

// Deposit is the part of the order paid upfront, by manual transfer, before
// crafting starts.
type Deposit struct {
	// Percent is the deposit as a share of the items' subtotal.
	Percent float64           `json:"percent" validate:"gte=0,lte=100"`
	Amount  float64           `json:"amount" validate:"gte=0"`
	Status  DepositStatusEnum `json:"status"`
	// RejectionNote tells the customer why their last proof was rejected.
	RejectionNote string `json:"rejection_note,omitzero"`
}

// Required reports whether the order asks for a deposit.
func (d Deposit) Required() bool {
	return d.Amount > 0
}

// AcceptsProofs reports whether the customer can upload a transfer proof.
func (d Deposit) AcceptsProofs() bool {
	return d.Required() && (d.Status == DepositAwaiting || d.Status == DepositProofSubmitted)
}

// Proof is a payment proof (transfer screenshot or receipt) the customer
// uploaded. Files are private: served only to staff and the order's owner.
type Proof struct {
	ID          string    `json:"id"`
	FileKey     string    `json:"-"`
	ContentType string    `json:"content_type"`
	Note        string    `json:"note,omitzero"`
	UploadedAt  time.Time `json:"uploaded_at"`
}

// IsImage reports whether the proof is an image (as opposed to a PDF).
func (p Proof) IsImage() bool {
	return p.ContentType != "application/pdf"
}

type ReceivedAmount struct {
	Amount float64   `json:"amount" validate:"required,gt=0"`
	Date   time.Time `json:"date" validate:"required"`
	// PaymentID is the online payment this amount came from (empty for
	// amounts staff recorded by hand).
	PaymentID string `json:"payment_id,omitzero"`
	// Provider is the online payment's provider (e.g. PAYMOB).
	Provider string `json:"provider,omitzero"`
}

// Online reports whether the amount was paid online.
func (r ReceivedAmount) Online() bool {
	return r.PaymentID != ""
}

type Item struct {
	ID       string           `json:"id" validate:"omitempty,ulid"`
	Progress ItemProgressEnum `json:"progress" validate:"omitempty"`

	CraftsmanID string `json:"craftsman_id,omitzero" validate:"omitempty,ulid"`

	CustomUnitPrice float64 `json:"custom_price" validate:"gte=0"`
	Quantity        uint16  `json:"quantity" validate:"gte=1"`

	Snapshot ItemSnapshot `json:"snapshot"`

	Product   *product.Product `json:"product"`
	Craftsman *user.User       `json:"craftsman"`
}

type ItemSnapshot struct {
	// Custom marks a one-off piece from a custom request: it has no
	// product or variant, only a name and a quoted price.
	Custom bool `json:"custom,omitzero"`

	ProductID string `json:"product_id"`

	ProductName string               `json:"name" conform:"trim,title" validate:"required,min=3,max=255"`
	Category    product.CategoryEnum `json:"category" conform:"trim,upper" validate:"required"`

	VariantID   string            `json:"variant_id" validate:"required_unless=Custom true,omitempty,ulid"`
	VariantName string            `json:"variant_name" conform:"trim,title" validate:"required_unless=Custom true,omitempty,min=3,max=255"`
	SKU         string            `json:"sku"`
	Options     map[string]string `json:"options"`

	// Personalization is what the customer had personalized, with each
	// field's surcharge per unit.
	Personalization []product.PersonalizationValue `json:"personalization,omitzero"`
	// Surcharge is the personalization's part of Price.
	Surcharge float64 `json:"surcharge,omitzero"`

	// Price is the unit price, personalization surcharge included.
	Price float64 `json:"price" validate:"required,gte=0"`

	TimeToCraft time.Duration `json:"time_to_craft"`

	// StockReserved means the item took in-stock units at checkout, which
	// go back to stock if the order is canceled.
	StockReserved bool `json:"-"`
}

// Personalized reports whether the item was personalized.
func (s ItemSnapshot) Personalized() bool {
	return len(s.Personalization) > 0
}

// Title is the item's name with its variant, e.g. "Wallet · Black".
func (s ItemSnapshot) Title() string {
	if s.VariantName == "" {
		return s.ProductName
	}
	return s.ProductName + " · " + s.VariantName
}

func (o *Order) RefView() string {
	if o.Ref == "" {
		return ""
	}
	return fmt.Sprintf("%s-%s", o.Ref[:splitRefOnIdx], o.Ref[splitRefOnIdx:])
}

func (o *Order) Subtotal() float64 {
	var sum float64
	for _, item := range o.Items {
		sum += item.TotalPrice()
	}
	return sum
}

func (o *Order) TimeToCraft() time.Duration {
	var duration time.Duration
	for i, item := range o.Items {
		if item.Snapshot.TimeToCraft > 0 {
			duration += item.Snapshot.TimeToCraft * time.Duration(item.Quantity)
		} else if item.Product != nil && len(item.Product.Variants) > i {
			vIdx := slices.IndexFunc(item.Product.Variants, func(v product.Variant) bool {
				return v.ID == item.Snapshot.VariantID
			})
			if vIdx < 0 || vIdx >= len(item.Product.Variants) {
				continue
			}
			duration += item.Product.Variants[vIdx].TimeToCraft * time.Duration(item.Quantity)
		}
	}
	return duration
}

func (o *Order) TotalPrice() float64 {
	var total float64

	var subtotal float64 = o.Subtotal()

	var discountsPercentage float64
	var taxesPercentage float64
	var feesPercentage float64
	var shippingPercentage float64

	for _, addon := range o.PriceAddons {
		if !addon.IsPercentage {
			if addon.Kind == PriceAddonKindDiscount {
				total -= addon.Amount
			} else {
				total += addon.Amount
			}
			continue
		}

		switch addon.Kind {
		case PriceAddonKindTaxes:
			taxesPercentage = addon.Amount / 100
		case PriceAddonKindFees:
			feesPercentage = addon.Amount / 100
		case PriceAddonKindShipping:
			shippingPercentage = addon.Amount / 100
		case PriceAddonKindDiscount:
			discountsPercentage = addon.Amount / 100
		}
	}

	total += subtotal
	total += subtotal * feesPercentage
	total += subtotal * shippingPercentage
	total -= subtotal * discountsPercentage

	total += total * taxesPercentage

	return total
}

func (o *Order) RemainingAmount() float64 {
	return o.TotalPrice() - o.AmountPaid()
}

// AmountPaid is the sum of the amounts received, online or by hand.
func (o *Order) AmountPaid() float64 {
	var paid float64
	for _, received := range o.ReceivedAmounts {
		paid += received.Amount
	}
	return paid
}

// ProofByID returns the payment proof with id.
func (o *Order) ProofByID(id string) (*Proof, bool) {
	for i := range o.PaymentProofs {
		if o.PaymentProofs[i].ID == id {
			return &o.PaymentProofs[i], true
		}
	}
	return nil, false
}

// ShippingFee is the order's flat shipping addons.
func (o *Order) ShippingFee() float64 {
	var fee float64
	for _, a := range o.PriceAddons {
		if a.Kind == PriceAddonKindShipping && !a.IsPercentage {
			fee += a.Amount
		}
	}
	return fee
}

// BalanceDue is what's left to pay once the deposit is paid (cash on
// delivery for storefront orders). Orders paid in full online owe nothing.
func (o *Order) BalanceDue() float64 {
	if o.PaymentMethod == PaymentOnline {
		return max(o.TotalPrice()-o.AmountPaid(), 0)
	}
	return max(o.TotalPrice()-o.Deposit.Amount, 0)
}

// SourceOrStaff is the order's source, staff for older orders without one.
func (o *Order) SourceOrStaff() SourceEnum {
	if o.Source == "" {
		return SourceStaff
	}
	return o.Source
}

func (o *Order) NotFullyPaid() bool {
	return o.RemainingAmount() > 0
}

func (i *Item) TotalPrice() float64 {
	if i.CustomUnitPrice > 0 {
		return i.CustomUnitPrice * float64(i.Quantity)
	}
	return i.Snapshot.Price * float64(i.Quantity)
}
