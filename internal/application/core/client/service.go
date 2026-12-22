package client

import (
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/user"
)

type ClientService interface {
	GetClients(claims *jwtadapter.AccessClaims) ([]Client, error)
	GetClientByID(claims *jwtadapter.AccessClaims, id string) (*Client, error)
	// GetClientByUserID returns the client linked to userID. Staff can look
	// up any user; others only themselves.
	GetClientByUserID(claims *jwtadapter.AccessClaims, userID string) (*Client, error)
	CreateClient(claims *jwtadapter.AccessClaims, client *Client) (*Client, error)
	UpdateClientByID(claims *jwtadapter.AccessClaims, id string, client *Client) (*Client, error)

	// EnsureClientForUser returns the client linked to usr, creating it (or
	// linking a staff-created client with usr's email, when usr's email is
	// verified) if there's none.
	//
	// It's a system-level call that doesn't authorize: it's for the sign-up
	// and sign-in flows, and for loading the signed-in user's own client.
	// Never pass it a user taken from request input.
	EnsureClientForUser(usr *user.User) (*Client, error)
	// SyncClientName is EnsureClientForUser that also renames the client
	// after usr (e.g. after a profile update). Also system-level.
	SyncClientName(usr *user.User) (*Client, error)

	// Address book. Customers manage their own client's addresses; staff
	// writers (see CreateClient) can manage anyone's.
	AddAddress(claims *jwtadapter.AccessClaims, clientID string, addr *Address) (*Client, error)
	UpdateAddress(claims *jwtadapter.AccessClaims, clientID, addressID string, addr *Address) (*Client, error)
	DeleteAddress(claims *jwtadapter.AccessClaims, clientID, addressID string) (*Client, error)
	SetDefaultAddress(claims *jwtadapter.AccessClaims, clientID, addressID string) (*Client, error)
}
