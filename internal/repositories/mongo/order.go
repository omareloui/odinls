package mongo

import (
	"context"
	"errors"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
)

var orderObjectIDKeys = []bsonutils.OptsFunc{
	bsonutils.WithObjectID("client"),
	bsonutils.WithObjectID("items._id"),
	bsonutils.WithObjectID("items.craftsman"),
	bsonutils.WithObjectID("items.snapshot.product"),
	bsonutils.WithObjectID("items.snapshot.variant_id"),
	// Populated fields are read-only views; never persist them.
	bsonutils.WithFieldToRemove("populated_client"),
}

// assignItemIDs gives every item without an id a new ObjectID, so items can
// be referenced (and their progress tracked) across updates.
func assignItemIDs(ord *order.Order) {
	for i := range ord.Items {
		if ord.Items[i].ID == "" {
			ord.Items[i].ID = primitive.NewObjectID().Hex()
		}
		ord.Items[i].Product = nil
		ord.Items[i].Craftsman = nil
	}
}

func (r *repository) GetOrders(ctx context.Context, options ...order.RetrieveOptsFunc) ([]order.Order, error) {
	opts := order.ParseRetrieveOpts(options...)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	match := bson.M{}
	if opts.Source == order.SourceStaff {
		match["source"] = bson.M{"$in": bson.A{order.SourceStaff, nil}}
	} else if opts.Source != "" {
		match["source"] = opts.Source
	}
	if opts.DepositStatus != "" {
		match["deposit.status"] = opts.DepositStatus
	}

	return PopulateAggregation[order.Order](ctx, r.ordersColl, bson.A{
		bson.M{"$match": match},
		bson.M{"$sort": bson.D{{Key: "created_at", Value: -1}}},
	}, r.orderOptsToPopulateOpts(opts)...)
}

func (r *repository) GetOrderByRef(ctx context.Context, ref string, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	opts := order.ParseRetrieveOpts(options...)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	docs, err := PopulateAggregation[order.Order](ctx, r.ordersColl, bson.A{
		bson.M{"$match": bson.M{"ref": ref}},
		bson.M{"$limit": 1},
	}, r.orderOptsToPopulateOpts(opts)...)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, errs.ErrDocumentNotFound
	}
	return &docs[0], nil
}

func (r *repository) GetOrderByCheckoutToken(ctx context.Context, clientID, token string) (*order.Order, error) {
	objID, err := primitive.ObjectIDFromHex(clientID)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	ord := new(order.Order)
	err = r.ordersColl.FindOne(ctx, bson.M{"client": objID, "checkout_token": token}).Decode(ord)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errs.ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	return ord, nil
}

func (r *repository) GetOrdersByClientID(ctx context.Context, clientID string) ([]order.Order, error) {
	objID, err := primitive.ObjectIDFromHex(clientID)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return PopulateAggregation[order.Order](ctx, r.ordersColl, bson.A{
		bson.M{"$match": bson.M{"client": objID}},
		bson.M{"$sort": bson.D{{Key: "created_at", Value: -1}}},
	})
}

func (r *repository) GetOrderByID(ctx context.Context, id string, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	opts := order.ParseRetrieveOpts(options...)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return PopulateAggregationByID[order.Order](ctx, r.ordersColl, id, r.orderOptsToPopulateOpts(opts)...)
}

func (r *repository) CreateOrder(ctx context.Context, ord *order.Order, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	assignItemIDs(ord)
	ord.Client = nil

	res, err := InsertStruct(ctx, r.ordersColl, ord, orderObjectIDKeys...)
	if err != nil {
		return nil, err
	}

	return r.GetOrderByID(ctx, res.ID, options...)
}

func (r *repository) UpdateOrderByID(ctx context.Context, id string, ord *order.Order, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	assignItemIDs(ord)
	ord.Client = nil

	_, err := UpdateStructByID(ctx, r.ordersColl, id, ord, orderObjectIDKeys...)
	if err != nil {
		return nil, err
	}
	return r.GetOrderByID(ctx, id, options...)
}

func (r *repository) orderOptsToPopulateOpts(opts *order.RetrieveOpts) []populateOpts {
	return []populateOpts{
		{
			include:      opts.PopulateClient,
			from:         clientsCollectionName,
			foreignField: "_id",
			localField:   "client",
			as:           "populated_client",
		},
		{
			include:      opts.PopulateCraftsmen,
			from:         usersCollectionName,
			foreignField: "_id",
			localField:   "items.$.craftsman",
			as:           "items.$.populated_craftsman",
		},
		{
			include:      opts.PopulateItemProducts,
			from:         productsCollectionName,
			foreignField: "_id",
			localField:   "items.$.snapshot.product",
			as:           "items.$.populated_product",
		},
	}
}

func (r *repository) GetOrdersByCraftsmanID(ctx context.Context, craftsmanID string) ([]order.Order, error) {
	objID, err := primitive.ObjectIDFromHex(craftsmanID)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return PopulateAggregation[order.Order](ctx, r.ordersColl, bson.A{
		bson.M{"$match": bson.M{"items.craftsman": objID}},
		bson.M{"$sort": bson.D{{Key: "created_at", Value: -1}}},
	})
}
