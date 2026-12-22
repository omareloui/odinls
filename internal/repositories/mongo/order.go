package mongo

import (
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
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

func (r *repository) GetOrders(options ...order.RetrieveOptsFunc) ([]order.Order, error) {
	opts := order.ParseRetrieveOpts(options...)

	ctx, cancel := r.newCtx()
	defer cancel()

	return PopulateAggregation[order.Order](ctx, r.ordersColl, bson.A{}, r.orderOptsToPopulateOpts(opts)...)
}

func (r *repository) GetOrderByID(id string, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	opts := order.ParseRetrieveOpts(options...)

	ctx, cancel := r.newCtx()
	defer cancel()

	return PopulateAggregationByID[order.Order](ctx, r.ordersColl, id, r.orderOptsToPopulateOpts(opts)...)
}

func (r *repository) CreateOrder(ord *order.Order, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	assignItemIDs(ord)
	ord.Client = nil

	res, err := InsertStruct(ctx, r.ordersColl, ord, orderObjectIDKeys...)
	if err != nil {
		return nil, err
	}

	return r.GetOrderByID(res.ID, options...)
}

func (r *repository) UpdateOrderByID(id string, ord *order.Order, options ...order.RetrieveOptsFunc) (*order.Order, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	assignItemIDs(ord)
	ord.Client = nil

	_, err := UpdateStructByID(ctx, r.ordersColl, id, ord, orderObjectIDKeys...)
	if err != nil {
		return nil, err
	}
	return r.GetOrderByID(id, options...)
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
