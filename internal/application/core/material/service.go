package material

import "context"

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

type MaterialService interface {
	GetMaterials(ctx context.Context, claims *jwtadapter.AccessClaims, opts ...RetrieveOptsFunc) ([]Material, error)
	GetMaterialByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Material, error)
	CreateMaterial(ctx context.Context, claims *jwtadapter.AccessClaims, mat *Material, opts ...RetrieveOptsFunc) (*Material, error)
	UpdateMaterialByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, mat *Material, opts ...RetrieveOptsFunc) (*Material, error)
}
