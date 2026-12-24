package counter

import (
	"context"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
)

type counterService struct {
	repo CounterRepository
}

func NewCounterService(repo CounterRepository) *counterService {
	return &counterService{
		repo: repo,
	}
}

func (s *counterService) AddOneToProduct(ctx context.Context, claims *jwtadapter.AccessClaims, category string) (uint8, error) {
	if claims == nil || (!claims.IsCraftsman() && !claims.Role.IsAdmin()) {
		return 0, errs.ErrForbidden
	}

	return s.repo.AddOneToProduct(ctx, category)
}

func (s *counterService) AddOneToOrder(ctx context.Context, claims *jwtadapter.AccessClaims) (uint, error) {
	if claims == nil || (!claims.IsCraftsman() && !claims.Role.IsAdmin()) {
		return 0, errs.ErrForbidden
	}

	return s.repo.AddOneToOrder(ctx)
}

func (s *counterService) NextOrderNumber(ctx context.Context) (uint, error) {
	return s.repo.AddOneToOrder(ctx)
}
