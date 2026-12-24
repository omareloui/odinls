package customrequest

import "math"

// StatusEnum is where a custom request stands.
type StatusEnum string

const (
	// StatusRequested is a new request waiting for a quote.
	StatusRequested StatusEnum = "REQUESTED"
	// StatusQuoted has a quote waiting for the customer.
	StatusQuoted StatusEnum = "QUOTED"
	// StatusAccepted is a quote the customer accepted; it has an order.
	StatusAccepted StatusEnum = "ACCEPTED"
	// StatusDeclined is a request the atelier turned down, or a quote the
	// customer declined.
	StatusDeclined StatusEnum = "DECLINED"
	// StatusExpired is a quote that ran out before it was accepted. Staff
	// can quote it again.
	StatusExpired StatusEnum = "EXPIRED"
	// StatusCanceled is a request the customer withdrew before a quote.
	StatusCanceled StatusEnum = "CANCELED"
)

func (s StatusEnum) View() string {
	v := map[StatusEnum]string{
		StatusRequested: "Awaiting quote",
		StatusQuoted:    "Quote ready",
		StatusAccepted:  "Accepted",
		StatusDeclined:  "Declined",
		StatusExpired:   "Quote expired",
		StatusCanceled:  "Canceled",
	}[s]
	if v == "" {
		return string(s)
	}
	return v
}

func StatusesEnums() []StatusEnum {
	return []StatusEnum{StatusRequested, StatusQuoted, StatusAccepted, StatusDeclined, StatusExpired, StatusCanceled}
}

// IsValid reports whether s is a known status.
func (s StatusEnum) IsValid() bool {
	for _, e := range StatusesEnums() {
		if e == s {
			return true
		}
	}
	return false
}

// ClosedByEnum is who closed a request.
type ClosedByEnum string

const (
	ClosedByCustomer ClosedByEnum = "CUSTOMER"
	ClosedByStaff    ClosedByEnum = "STAFF"
)

func (c ClosedByEnum) View() string {
	return map[ClosedByEnum]string{
		ClosedByCustomer: "you",
		ClosedByStaff:    "the atelier",
	}[c]
}

// depositAmount is percent of price rounded up to a whole pound, the way
// orders compute deposits.
func depositAmount(price, percent float64) float64 {
	amount := math.Ceil(math.Round(price*percent)/100 - 1e-9)
	return min(max(amount, 0), math.Ceil(price))
}
