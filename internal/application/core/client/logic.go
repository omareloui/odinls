package client

import (
	"context"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

type clientService struct {
	repo      ClientRepository
	tx        interfaces.Transactor
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer
}

func NewClientService(clientRepository ClientRepository, tx interfaces.Transactor, validator interfaces.Validator, sanitizer interfaces.Sanitizer) *clientService {
	return &clientService{
		repo:      clientRepository,
		tx:        interfaces.OrNoTx(tx),
		validator: validator,
		sanitizer: sanitizer,
	}
}

func (s *clientService) GetClients(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Client, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetClients(ctx)
}

func (s *clientService) GetClientByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string) (*Client, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetClientByID(ctx, id)
}

func (s *clientService) GetClientByUserID(ctx context.Context, claims *jwtadapter.AccessClaims, userID string) (*Client, error) {
	if claims == nil || userID == "" || (claims.ID != userID && !claims.IsStaff()) {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetClientByUserID(ctx, userID)
}

func (s *clientService) CreateClient(ctx context.Context, claims *jwtadapter.AccessClaims, client *Client) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		err := s.sanitizeClient(client)
		if err != nil {
			return nil, err
		}

		if err := s.validator.Validate(client); err != nil {
			return nil, err
		}

		return s.repo.CreateClient(ctx, client)
	})
}

func (s *clientService) UpdateClientByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, client *Client) (*Client, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Client, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		err := s.sanitizeClient(client)
		if err != nil {
			return nil, err
		}

		if err := s.validator.Validate(client); err != nil {
			return nil, err
		}

		return s.repo.UpdateClientByID(ctx, id, client)
	})
}

// canWrite reports whether the claims can create or update clients: admins
// and craftsmen (who take orders for clients).
func canWrite(claims *jwtadapter.AccessClaims) bool {
	return claims != nil && (claims.Role.IsAdmin() || claims.IsCraftsman())
}

func (s *clientService) sanitizeClient(cli *Client) error {
	err := s.sanitizer.SanitizeStruct(cli)
	if err != nil {
		return errs.ErrSanitizer
	}

	cli.ContactInfo.Locations = s.sanitizer.TrimMap(cli.ContactInfo.Locations)
	cli.ContactInfo.Emails = s.sanitizer.TrimMap(cli.ContactInfo.Emails)
	cli.ContactInfo.Links = s.sanitizer.TrimMap(cli.ContactInfo.Links)
	cli.ContactInfo.PhoneNumbers = s.sanitizer.TrimMap(cli.ContactInfo.PhoneNumbers)
	return nil
}
