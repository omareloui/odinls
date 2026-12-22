package handler

import (
	"context"
	"regexp"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/middleware"
	"github.com/omareloui/odinls/internal/application/core/user"
)

var nonDigitRegexp *regexp.Regexp = regexp.MustCompile(`\D+`)

func getClaims(ctx context.Context) *jwtadapter.AccessClaims {
	v := ctx.Value(middleware.AccessClaimsCtxKey{})
	if v == nil {
		return nil
	}
	return v.(*jwtadapter.AccessClaims)
}

func getRefreshClaims(ctx context.Context) *jwtadapter.RefreshClaims {
	v := ctx.Value(middleware.RefreshClaimsCtxKey{})
	if v == nil {
		return nil
	}
	return v.(*jwtadapter.RefreshClaims)
}

// actorFromClaims returns the claims as a user.Actor, or a nil interface when
// there are no claims (avoiding a non-nil interface holding a nil pointer).
func actorFromClaims(claims *jwtadapter.AccessClaims) user.Actor {
	if claims == nil {
		return nil
	}
	return claims
}
