package client

type ClientRepository interface {
	GetClients() ([]Client, error)
	GetClientByID(id string) (*Client, error)
	// GetClientByUserID returns the client linked to the user account.
	GetClientByUserID(userID string) (*Client, error)
	// GetUnlinkedClientByEmail returns a client that isn't linked to a user
	// and has email among its contact emails.
	GetUnlinkedClientByEmail(email string) (*Client, error)
	CreateClient(client *Client) (*Client, error)
	UpdateClientByID(id string, client *Client) (*Client, error)
	// LinkClientToUser sets the client's user.
	LinkClientToUser(id, userID string) (*Client, error)
	UpdateClientName(id, name string) (*Client, error)
	// SetClientAddresses replaces the client's addresses.
	SetClientAddresses(id string, addrs []Address) (*Client, error)
}
