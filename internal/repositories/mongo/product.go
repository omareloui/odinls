package mongo

import (
	"fmt"
	"time"

	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/options"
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

func (r *repository) GetProductBySlug(slug string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := r.newCtx()
	defer cancel()

	docs, err := PopulateAggregation[product.Product](ctx, r.productsColl,
		bson.A{
			bson.M{"$match": bson.M{"$or": bson.A{
				bson.M{"slug": slug},
				bson.M{"slug_history": slug},
			}}},
			bson.M{"$limit": 1},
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

func (r *repository) SlugTaken(slug, excludeID string) (bool, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	filter := bson.M{"$or": bson.A{
		bson.M{"slug": slug},
		bson.M{"slug_history": slug},
	}}
	if excludeID != "" {
		objID, err := primitive.ObjectIDFromHex(excludeID)
		if err != nil {
			return false, errs.ErrInvalidID
		}
		filter["_id"] = bson.M{"$ne": objID}
	}

	n, err := r.productsColl.CountDocuments(ctx, filter, options.Count().SetLimit(1))
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r *repository) FindPublishedProducts(filter product.CatalogFilter, page product.Page) ([]product.Product, int, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	page = page.Normalized()

	match := bson.M{"published": true}
	if filter.Category != "" {
		match["category"] = filter.Category
	}
	if filter.FeaturedOnly {
		match["featured"] = true
	}

	findOpts := options.Find().
		SetSkip(int64(page.Skip())).
		SetLimit(int64(page.Size))
	if filter.Query != "" {
		match["$text"] = bson.M{"$search": filter.Query}
		findOpts.SetSort(bson.D{{Key: "score", Value: bson.M{"$meta": "textScore"}}, {Key: "_id", Value: -1}})
	} else {
		findOpts.SetSort(bson.D{{Key: "featured", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: -1}})
	}

	total, err := r.productsColl.CountDocuments(ctx, match)
	if err != nil {
		return nil, 0, err
	}

	cur, err := r.productsColl.Find(ctx, match, findOpts)
	if err != nil {
		return nil, 0, err
	}

	prods := []product.Product{}
	if err := cur.All(ctx, &prods); err != nil {
		return nil, 0, err
	}

	return prods, int(total), nil
}

func (r *repository) UpdateProductImages(id string, images []product.Image, variantImages map[string][]product.Image) (*product.Product, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	objID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	if images == nil {
		images = []product.Image{}
	}
	set := bson.M{"images": images, "updated_at": time.Now()}
	arrayFilters := bson.A{}
	i := 0
	for variantID, imgs := range variantImages {
		vObjID, err := primitive.ObjectIDFromHex(variantID)
		if err != nil {
			return nil, errs.ErrInvalidID
		}
		if imgs == nil {
			imgs = []product.Image{}
		}
		name := fmt.Sprintf("v%d", i)
		set[fmt.Sprintf("variants.$[%s].images", name)] = imgs
		arrayFilters = append(arrayFilters, bson.M{name + "._id": vObjID})
		i++
	}

	updateOpts := options.Update()
	if len(arrayFilters) > 0 {
		updateOpts.SetArrayFilters(options.ArrayFilters{Filters: arrayFilters})
	}

	res, err := r.productsColl.UpdateOne(ctx, bson.M{"_id": objID}, bson.M{"$set": set}, updateOpts)
	if err != nil {
		return nil, err
	}
	if res.MatchedCount == 0 {
		return nil, errs.ErrDocumentNotFound
	}

	return r.GetProductByID(id)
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
