package mongo

import (
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func (r *repository) GetProducts(options ...product.RetrieveOptsFunc) ([]product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := r.newCtx()
	defer cancel()

	return PopulateAggregation[product.Product](ctx, r.productsColl, bson.A{}, r.productOptsToPopulateOpts(opts)...)
}

func (r *repository) GetProductByID(id string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := r.newCtx()
	defer cancel()

	return PopulateAggregationByID[product.Product](ctx, r.productsColl, id, r.productOptsToPopulateOpts(opts)...)
}

func (r *repository) GetProductByVariantID(id string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := r.newCtx()
	defer cancel()

	objID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	docs, err := PopulateAggregation[product.Product](ctx, r.productsColl,
		bson.A{
			bson.M{"$match": bson.M{"variants._id": objID}},
		},
		r.productOptsToPopulateOpts(opts)...)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, errs.ErrDocumentNotFound
	}

	return &docs[0], nil
}

// assignVariantIDs gives every variant without an id a new ObjectID, so
// orders can reference variants.
func assignVariantIDs(prod *product.Product) {
	for i := range prod.Variants {
		if prod.Variants[i].ID == "" {
			prod.Variants[i].ID = primitive.NewObjectID().Hex()
		}
	}
}

func (r *repository) CreateProduct(prod *product.Product, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	assignVariantIDs(prod)
	doc, err := InsertStruct(ctx, r.productsColl, prod, bsonutils.WithObjectID("variants._id"))
	if err != nil {
		return nil, err
	}

	return r.GetProductByID(doc.ID, options...)
}

func (r *repository) UpdateProductByID(id string, prod *product.Product, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	assignVariantIDs(prod)
	doc, err := UpdateStructByID(ctx, r.productsColl, id, prod, bsonutils.WithObjectID("variants._id"))
	if err != nil {
		return nil, err
	}

	return r.GetProductByID(doc.ID, options...)
}

func (r *repository) productOptsToPopulateOpts(opts *product.RetrieveOpts) []populateOpts {
	return []populateOpts{{
		include:      opts.PopulateUsedMaterial,
		from:         usersCollectionName,
		foreignField: "_id",
		localField:   "variant.$.material_usage.$.material_id",
		as:           "variant.$.material_usage.$.populated_material",
	}}
}
