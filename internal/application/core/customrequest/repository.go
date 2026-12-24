package customrequest

import (
	"errors"
	"time"
)

// ErrConflict is an update of a request that changed since it was read.
var ErrConflict = errors.New("the request changed meanwhile, please try again")

type CustomRequestRepository interface {
	CreateRequest(r *CustomRequest) (*CustomRequest, error)
	GetRequestByID(id string) (*CustomRequest, error)
	GetRequestByRef(ref string) (*CustomRequest, error)
	// GetRequests lists requests, newest first; an empty status lists all.
	GetRequests(status StatusEnum) ([]CustomRequest, error)
	// GetRequestsByUserID lists the user's requests, newest first.
	GetRequestsByUserID(userID string) ([]CustomRequest, error)
	// UpdateRequest saves r if it wasn't updated since prevUpdatedAt, else
	// returns ErrConflict.
	UpdateRequest(r *CustomRequest, prevUpdatedAt time.Time) (*CustomRequest, error)
	// AddRequestMessage appends m to the request's thread.
	AddRequestMessage(id string, m Message) (*CustomRequest, error)
}
