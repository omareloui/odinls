package mongo

import (
	"github.com/omareloui/odinls/internal/application/core/client"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func (r *repository) GetClients() ([]client.Client, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return GetAll[client.Client](ctx, r.clientsColl)
}

func (r *repository) GetClientByID(id string) (*client.Client, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return GetByID[client.Client](ctx, r.clientsColl, id)
}

func (r *repository) GetClientByUserID(userID string) (*client.Client, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	// The user ref may be stored as a hex string or an ObjectID.
	ids := bson.A{userID}
	if objID, err := primitive.ObjectIDFromHex(userID); err == nil {
		ids = append(ids, objID)
	}

	return GetOne[client.Client](ctx, r.clientsColl, bson.M{"user": bson.M{"$in": ids}})
}

func (r *repository) CreateClient(cli *client.Client) (*client.Client, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return InsertStruct(ctx, r.clientsColl, cli)
}

func (r *repository) UpdateClientByID(id string, cli *client.Client) (*client.Client, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return UpdateStructByID[client.Client](ctx, r.clientsColl, id, cli)
}
