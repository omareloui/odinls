package client

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/interfaces"
)

// MaxAddresses caps a client's address book.
const MaxAddresses = 20

var ErrTooManyAddresses = errors.New("too many addresses")

func (s *clientService) EnsureClientForUser(ctx context.Context, usr *user.User) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		if usr == nil || usr.ID == "" {
			return nil, errs.ErrForbidden
		}

		cli, err := s.repo.GetClientByUserID(ctx, usr.ID)
		if err == nil {
			return cli, nil
		}
		if !errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, err
		}

		// Only a verified email proves the user is the person staff recorded.
		if usr.EmailVerified && usr.Email != "" {
			cli, err := s.repo.GetUnlinkedClientByEmail(ctx, strings.ToLower(usr.Email))
			if err == nil {
				return s.repo.LinkClientToUser(ctx, cli.ID, usr.ID)
			}
			if !errors.Is(err, errs.ErrDocumentNotFound) {
				return nil, err
			}
		}

		cli = &Client{
			UserID: usr.ID,
			ContactInfo: ContactInfo{
				Emails: map[string]string{"account": usr.Email},
			},
		}
		if usr.Phone != "" {
			cli.ContactInfo.PhoneNumbers = map[string]string{"account": usr.Phone}
		}
		if err := s.sanitizeClient(cli); err != nil {
			return nil, err
		}

		for _, name := range clientNamesFor(usr) {
			cli.Name = name
			if verr := s.validator.Validate(cli); verr != nil {
				continue
			}
			created, err := s.repo.CreateClient(ctx, cli)
			if errors.Is(err, errs.ErrDocumentAlreadyExists) {
				continue
			}
			return created, err
		}
		return nil, errs.ErrDocumentAlreadyExists
	})
}

func (s *clientService) SyncClientName(ctx context.Context, usr *user.User) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		cli, err := s.EnsureClientForUser(ctx, usr)
		if err != nil {
			return nil, err
		}

		for _, name := range clientNamesFor(usr) {
			probe := &Client{Name: name}
			if err := s.sanitizer.SanitizeStruct(probe); err != nil {
				return nil, errs.ErrSanitizer
			}
			if probe.Name == cli.Name {
				return cli, nil
			}
			if s.validator.Validate(probe) != nil {
				continue
			}
			updated, err := s.repo.UpdateClientName(ctx, cli.ID, probe.Name)
			if errors.Is(err, errs.ErrDocumentAlreadyExists) {
				continue
			}
			return updated, err
		}
		// No usable name is free; keep the current one.
		return cli, nil
	})
}

// clientNamesFor lists the names to try for usr's client, in order. Client
// names are unique, so the username disambiguates customers sharing a name.
func clientNamesFor(usr *user.User) []string {
	full := strings.TrimSpace(usr.Name.FullName())
	var names []string
	if full != "" {
		names = append(names, full)
		if usr.Username != "" {
			names = append(names, fmt.Sprintf("%s (%s)", full, usr.Username))
		}
	}
	if usr.Username != "" {
		names = append(names, usr.Username)
	}
	return names
}

func (s *clientService) AddAddress(ctx context.Context, claims *jwtadapter.AccessClaims, clientID string, addr *Address) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		cli, err := s.ownedClient(ctx, claims, clientID)
		if err != nil {
			return nil, err
		}
		if len(cli.Addresses) >= MaxAddresses {
			return nil, ErrTooManyAddresses
		}
		if err := s.cleanAddress(addr); err != nil {
			return nil, err
		}

		addr.ID = ids.New()
		addrs := append(slices.Clone(cli.Addresses), *addr)
		return s.repo.SetClientAddresses(ctx, cli.ID, withDefault(addrs, addr.ID, addr.IsDefault))
	})
}

func (s *clientService) UpdateAddress(ctx context.Context, claims *jwtadapter.AccessClaims, clientID, addressID string, addr *Address) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		cli, err := s.ownedClient(ctx, claims, clientID)
		if err != nil {
			return nil, err
		}
		idx := slices.IndexFunc(cli.Addresses, func(a Address) bool { return a.ID == addressID })
		if idx < 0 {
			return nil, errs.ErrDocumentNotFound
		}
		if err := s.cleanAddress(addr); err != nil {
			return nil, err
		}

		addr.ID = addressID
		addrs := slices.Clone(cli.Addresses)
		addrs[idx] = *addr
		return s.repo.SetClientAddresses(ctx, cli.ID, withDefault(addrs, addressID, addr.IsDefault))
	})
}

func (s *clientService) DeleteAddress(ctx context.Context, claims *jwtadapter.AccessClaims, clientID, addressID string) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		cli, err := s.ownedClient(ctx, claims, clientID)
		if err != nil {
			return nil, err
		}
		addrs := slices.DeleteFunc(slices.Clone(cli.Addresses), func(a Address) bool { return a.ID == addressID })
		if len(addrs) == len(cli.Addresses) {
			return nil, errs.ErrDocumentNotFound
		}
		return s.repo.SetClientAddresses(ctx, cli.ID, withDefault(addrs, "", false))
	})
}

func (s *clientService) SetDefaultAddress(ctx context.Context, claims *jwtadapter.AccessClaims, clientID, addressID string) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		cli, err := s.ownedClient(ctx, claims, clientID)
		if err != nil {
			return nil, err
		}
		if _, ok := cli.AddressByID(addressID); !ok {
			return nil, errs.ErrDocumentNotFound
		}
		return s.repo.SetClientAddresses(ctx, cli.ID, withDefault(slices.Clone(cli.Addresses), addressID, true))
	})
}

// ownedClient loads the client and checks the claims may manage it: its own
// user, or a staff writer.
func (s *clientService) ownedClient(ctx context.Context, claims *jwtadapter.AccessClaims, clientID string) (*Client, error) {
	if claims == nil {
		return nil, errs.ErrForbidden
	}
	cli, err := s.repo.GetClientByID(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if (cli.UserID == "" || cli.UserID != claims.ID) && !canWrite(claims) {
		return nil, errs.ErrForbidden
	}
	return cli, nil
}

func (s *clientService) cleanAddress(addr *Address) error {
	if err := s.sanitizer.SanitizeStruct(addr); err != nil {
		return errs.ErrSanitizer
	}

	verr := s.validator.Validate(addr)
	if addr.Governorate != "" && !addr.Governorate.IsValid() {
		if verr == nil {
			verr = &formmap.ValidationError{Errors: formmap.Errors{}}
		}
		verr.Errors["Governorate"] = formmap.ValidationField{Tag: "required", Field: "Governorate"}
	}
	if verr != nil && len(verr.Errors) > 0 {
		return verr
	}
	return nil
}

// withDefault makes sure exactly one address is the default (when there are
// any). With makeDefault, it's the address with id. Otherwise the current
// default stays, unless it's id itself (which just gave it up): then the
// first other address takes over, or id keeps it when it's the only one.
func withDefault(addrs []Address, id string, makeDefault bool) []Address {
	if len(addrs) == 0 {
		return addrs
	}

	target := ""
	if makeDefault {
		target = id
	} else {
		for _, a := range addrs {
			if a.IsDefault && a.ID != id {
				target = a.ID
				break
			}
		}
		if target == "" {
			for _, a := range addrs {
				if a.ID != id {
					target = a.ID
					break
				}
			}
		}
		if target == "" {
			target = addrs[0].ID
		}
	}

	for i := range addrs {
		addrs[i].IsDefault = addrs[i].ID == target
	}
	return addrs
}
