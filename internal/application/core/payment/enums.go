package payment

import (
	"math"
	"strings"
)

// ProviderEnum is who handled a payment.
type ProviderEnum string

const (
	ProviderPaymob ProviderEnum = "PAYMOB"
	ProviderFawry  ProviderEnum = "FAWRY"
	ProviderStripe ProviderEnum = "STRIPE"
	// ProviderManual is a transfer staff confirmed by hand.
	ProviderManual ProviderEnum = "MANUAL"
	// ProviderCOD is cash paid on delivery.
	ProviderCOD ProviderEnum = "COD"
)

// OnlineProviders are the providers with a payment gateway, in the order
// customers see them.
func OnlineProviders() []ProviderEnum {
	return []ProviderEnum{ProviderPaymob, ProviderFawry, ProviderStripe}
}

// ParseProvider reads a provider name in any case.
func ParseProvider(s string) (ProviderEnum, bool) {
	p := ProviderEnum(strings.ToUpper(strings.TrimSpace(s)))
	switch p {
	case ProviderPaymob, ProviderFawry, ProviderStripe, ProviderManual, ProviderCOD:
		return p, true
	}
	return "", false
}

// IsOnline reports whether the provider takes payments online.
func (p ProviderEnum) IsOnline() bool {
	switch p {
	case ProviderPaymob, ProviderFawry, ProviderStripe:
		return true
	}
	return false
}

func (p ProviderEnum) View() string {
	v := map[ProviderEnum]string{
		ProviderPaymob: "Paymob",
		ProviderFawry:  "Fawry",
		ProviderStripe: "Stripe",
		ProviderManual: "Transfer",
		ProviderCOD:    "Cash on delivery",
	}[p]
	if v == "" {
		return string(p)
	}
	return v
}

// Methods is how customers pay through the provider, for the checkout.
func (p ProviderEnum) Methods() string {
	return map[ProviderEnum]string{
		ProviderPaymob: "Card or mobile wallet",
		ProviderFawry:  "Card, wallet or cash at a Fawry outlet",
		ProviderStripe: "International card",
	}[p]
}

// StatusEnum is where a payment is at.
type StatusEnum string

const (
	StatusPending   StatusEnum = "PENDING"
	StatusSucceeded StatusEnum = "SUCCEEDED"
	StatusFailed    StatusEnum = "FAILED"
	// StatusRefunded is a payment sent back in full.
	StatusRefunded StatusEnum = "REFUNDED"
)

func (s StatusEnum) View() string {
	v := map[StatusEnum]string{
		StatusPending:   "Processing",
		StatusSucceeded: "Paid",
		StatusFailed:    "Failed",
		StatusRefunded:  "Refunded",
	}[s]
	if v == "" {
		return string(s)
	}
	return v
}

func roundMoney(v float64) float64 {
	return math.Round(v*100) / 100
}

// toCents is an EGP amount in piasters.
func toCents(v float64) int64 {
	return int64(math.Round(v * 100))
}
