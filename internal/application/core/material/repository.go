package material

import "context"

type MaterialRepository interface {
	GetMaterials(ctx context.Context, opts ...RetrieveOptsFunc) ([]Material, error)
	GetMaterialByID(ctx context.Context, id string, opts ...RetrieveOptsFunc) (*Material, error)
	CreateMaterial(ctx context.Context, mat *Material, opts ...RetrieveOptsFunc) (*Material, error)
	UpdateMaterialByID(ctx context.Context, id string, mat *Material, opts ...RetrieveOptsFunc) (*Material, error)
}
