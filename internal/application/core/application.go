package application

import (
	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/counter"
	"github.com/omareloui/odinls/internal/application/core/customrequest"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/material"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/supplier"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/interfaces"
	repository "github.com/omareloui/odinls/internal/repositories"
)

type Application struct {
	CartService          cart.CartService
	ClientService        client.ClientService
	CustomRequestService customrequest.CustomRequestService
	MaterialService      material.MaterialService
	OrderService         order.OrderService
	PaymentService       payment.PaymentService
	ProductService       product.ProductService
	SettingsService      settings.SettingsService
	ShippingService      shipping.ShippingService
	SupplierService      supplier.SupplierService
	UserService          user.UserService

	// Events carries what the services publish (orders placed, reset links
	// asked for, ...), once the write that made it commits. Subscribe to it
	// (e.g. email notifications) before serving requests.
	Events *events.Bus

	// Tx runs a unit of work in one transaction. Handlers that call several
	// services for one write wrap the calls in it; the services join it.
	Tx interfaces.Transactor
}

// Options are application settings that come from the environment.
type Options struct {
	// CustomMinDepositPercent is the least deposit percent personalized
	// pieces and custom requests ask for (product's default when 0).
	CustomMinDepositPercent float64
	// Payments are the online payment gateways (none turns online payments
	// off).
	Payments PaymentOptions
}

// PaymentOptions configure online payments.
type PaymentOptions struct {
	Gateways map[payment.ProviderEnum]interfaces.PaymentGateway
	Sandbox  bool
	// BaseURL is the public origin providers return to, when the store
	// settings have no site URL.
	BaseURL string
}

func NewApplication(
	repo repository.Repository,
	tx interfaces.Transactor,
	validator interfaces.Validator,
	sanitizer interfaces.Sanitizer,
	storage interfaces.Storage,
	imageProcessor interfaces.ImageProcessor,
	privateFiles interfaces.FileStore,
	opts Options,
) *Application {
	tx = interfaces.OrNoTx(tx)
	bus := events.NewBus()
	counterService := counter.NewCounterService(repo)

	clientService := client.NewClientService(repo, tx, validator, sanitizer)
	productService := product.NewProductService(repo, tx, validator, sanitizer, counterService, storage, imageProcessor, clientService,
		product.WithCustomMinDeposit(opts.CustomMinDepositPercent))
	settingsService := settings.NewSettingsService(repo, tx, validator, sanitizer)
	shippingService := shipping.NewShippingService(repo, tx, settingsService, validator, sanitizer)
	cartService := cart.NewCartService(repo, tx, productService)
	userService := user.NewUserService(repo, tx, validator, sanitizer, bus)

	orderService := order.NewOrderService(repo, tx, productService, counterService, validator, sanitizer, order.StorefrontDeps{
		Carts:    cartService,
		Clients:  clientService,
		Shipping: shippingService,
		Files:    privateFiles,
		Users:    userService,
		Events:   bus,
	})
	customRequestService := customrequest.NewCustomRequestService(repo, tx, validator, sanitizer, customrequest.Deps{
		Clients:           clientService,
		Orders:            orderService,
		Files:             privateFiles,
		Events:            bus,
		MinDepositPercent: opts.CustomMinDepositPercent,
	})

	paymentService := payment.NewPaymentService(repo, tx, payment.Deps{
		Orders:   orderService,
		Settings: settingsService,
		BaseURL:  opts.Payments.BaseURL,
		Gateways: opts.Payments.Gateways,
		Sandbox:  opts.Payments.Sandbox,
	})
	// Refund canceled orders paid online; keep manual deposits as payments.
	// Events reach subscribers after commit, outside the transaction.
	bus.Subscribe(paymentService.HandleEvent)

	return &Application{
		CartService:          cartService,
		ClientService:        clientService,
		CustomRequestService: customRequestService,
		MaterialService:      material.NewMaterialService(repo, tx, validator, sanitizer),
		OrderService:         orderService,
		PaymentService:       paymentService,
		ProductService:       productService,
		SettingsService:      settingsService,
		ShippingService:      shippingService,
		SupplierService:      supplier.NewSupplierService(repo, tx, validator, sanitizer),
		UserService:          userService,
		Events:               bus,
		Tx:                   tx,
	}
}
