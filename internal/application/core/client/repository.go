package client

import "context"

type ClientRepository interface {
	GetClients(ctx context.Context) ([]Client, error)
	GetClientByID(ctx context.Context, id string) (*Client, error)
	// GetClientByUserID returns the client linked to the user account.
	GetClientByUserID(ctx context.Context, userID string) (*Client, error)
	// GetUnlinkedClientByEmail returns a client that isn't linked to a user
	// and has email among its contact emails.
	GetUnlinkedClientByEmail(ctx context.Context, email string) (*Client, error)
	CreateClient(ctx context.Context, client *Client) (*Client, error)
	UpdateClientByID(ctx context.Context, id string, client *Client) (*Client, error)
	// LinkClientToUser sets the client's user.
	LinkClientToUser(ctx context.Context, id, userID string) (*Client, error)
	UpdateClientName(ctx context.Context, id, name string) (*Client, error)
	// SetClientAddresses replaces the client's addresses.
	SetClientAddresses(ctx context.Context, id string, addrs []Address) (*Client, error)
}
