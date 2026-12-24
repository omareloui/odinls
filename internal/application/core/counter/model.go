package counter

import (
	"time"
)

type ProductsCodes map[string]uint8

type Counter struct {
	ID            string        `json:"id"`
	OrdersNumber  uint          `json:"orders_number"`
	ProductsCodes ProductsCodes `json:"products_codes" validate:"required,dive,keys,required,min=3,max=255,not_blank,endkeys,required"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
