// Package supplier is meant for any leatherwork suppliers
package supplier

import "time"

type Supplier struct {
	ID string `json:"id" formfield:"-"`

	Name     string `json:"name" formfield:"name"`
	Location string `json:"location" formfield:"location"`

	Tags []string `json:"tags" formfield:"tags"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
