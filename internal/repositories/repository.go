package repository

import (
	"github.com/omareloui/phryx/internal/application/core/cart"
	"github.com/omareloui/phryx/internal/application/core/client"
	"github.com/omareloui/phryx/internal/application/core/counter"
	"github.com/omareloui/phryx/internal/application/core/customrequest"
	"github.com/omareloui/phryx/internal/application/core/material"
	"github.com/omareloui/phryx/internal/application/core/order"
	"github.com/omareloui/phryx/internal/application/core/payment"
	"github.com/omareloui/phryx/internal/application/core/product"
	"github.com/omareloui/phryx/internal/application/core/settings"
	"github.com/omareloui/phryx/internal/application/core/shipping"
	"github.com/omareloui/phryx/internal/application/core/supplier"
	"github.com/omareloui/phryx/internal/application/core/user"
)

type Repository interface {
	cart.CartRepository
	client.ClientRepository
	counter.CounterRepository
	customrequest.CustomRequestRepository
	material.MaterialRepository
	order.OrderRepository
	payment.PaymentRepository
	product.ProductRepository
	settings.SettingsRepository
	shipping.ShippingRepository
	supplier.SupplierRepository
	user.UserRepository
}
