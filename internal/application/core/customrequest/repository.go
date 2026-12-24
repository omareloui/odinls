package customrequest

import (
	"context"
	"errors"
	"time"
)

// ErrConflict is an update of a request that changed since it was read.
var ErrConflict = errors.New("the request changed meanwhile, please try again")

type CustomRequestRepository interface {
	CreateRequest(ctx context.Context, r *CustomRequest) (*CustomRequest, error)
	GetRequestByID(ctx context.Context, id string) (*CustomRequest, error)
	GetRequestByRef(ctx context.Context, ref string) (*CustomRequest, error)
	// GetRequests lists requests, newest first; an empty status lists all.
	GetRequests(ctx context.Context, status StatusEnum) ([]CustomRequest, error)
	// GetRequestsByUserID lists the user's requests, newest first.
	GetRequestsByUserID(ctx context.Context, userID string) ([]CustomRequest, error)
	// UpdateRequest saves r if it wasn't updated since prevUpdatedAt, else
	// returns ErrConflict.
	UpdateRequest(ctx context.Context, r *CustomRequest, prevUpdatedAt time.Time) (*CustomRequest, error)
	// AddRequestMessage appends m to the request's thread.
	AddRequestMessage(ctx context.Context, id string, m Message) (*CustomRequest, error)
}
