package shipping

import "time"

// Zone is the delivery offer for one governorate.
type Zone struct {
	Governorate Governorate `json:"governorate" formfield:"-" bson:"_id" validate:"required"`
	// Fee is the delivery fee in EGP (0 = free delivery).
	Fee float64 `json:"fee" formfield:"fee" bson:"fee" validate:"gte=0,lte=100000"`
	// Enabled offers delivery to the governorate at checkout.
	Enabled bool `json:"enabled" formfield:"enabled" bson:"enabled"`
	// EstimatedDays is the usual courier time once the order ships (0 =
	// unknown).
	EstimatedDays int `json:"estimated_days" formfield:"estimated_days" bson:"estimated_days" validate:"gte=0,lte=60"`

	UpdatedAt time.Time `json:"updated_at" formfield:"-" bson:"updated_at"`
}

// Quote is what shipping costs for a method (and, for delivery, a
// governorate).
type Quote struct {
	Method      Method
	Governorate Governorate
	Fee         float64
	// EstimatedDays is the courier time (0 = unknown, or pickup).
	EstimatedDays int
}
