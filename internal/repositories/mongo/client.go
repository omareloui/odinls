package mongo

import (
	"time"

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

func (r *repository) GetUnlinkedClientByEmail(email string) (*client.Client, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	filter := bson.M{
		"$or": bson.A{
			bson.M{"user": bson.M{"$exists": false}},
			bson.M{"user": nil},
			bson.M{"user": ""},
		},
		"$expr": bson.M{"$in": bson.A{email, bson.M{"$map": bson.M{
			"input": bson.M{"$objectToArray": bson.M{"$ifNull": bson.A{"$contact_info.emails", bson.M{}}}},
			"as":    "e",
			"in":    "$$e.v",
		}}}},
	}

	return GetOne[client.Client](ctx, r.clientsColl, filter)
}

func (r *repository) LinkClientToUser(id, userID string) (*client.Client, error) {
	return r.setClientFields(id, bson.M{"user": userID})
}

func (r *repository) UpdateClientName(id, name string) (*client.Client, error) {
	return r.setClientFields(id, bson.M{"name": name})
}

func (r *repository) SetClientAddresses(id string, addrs []client.Address) (*client.Client, error) {
	if addrs == nil {
		addrs = []client.Address{}
	}
	return r.setClientFields(id, bson.M{"addresses": addrs})
}

func (r *repository) setClientFields(id string, fields bson.M) (*client.Client, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	fields["updated_at"] = time.Now()
	return UpdateByID[client.Client](ctx, r.clientsColl, id, bson.M{"$set": fields})
}
