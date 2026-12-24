package mongo

import (
	"context"
	"fmt"
	"time"

	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (r *repository) GetProducts(ctx context.Context, options ...product.RetrieveOptsFunc) ([]product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return PopulateAggregation[product.Product](ctx, r.productsColl, bson.A{}, r.productOptsToPopulateOpts(opts)...)
}

func (r *repository) GetProductByID(ctx context.Context, id string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return PopulateAggregationByID[product.Product](ctx, r.productsColl, id, r.productOptsToPopulateOpts(opts)...)
}

func (r *repository) GetProductByVariantID(ctx context.Context, id string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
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

func (r *repository) GetProductBySlug(ctx context.Context, slug string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	opts := product.ParseRetrieveOpts(options...)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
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

func (r *repository) SlugTaken(ctx context.Context, slug, excludeID string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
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

// publishedMatch matches products the storefront can show: published, with
// at least one visible variant.
func publishedMatch() bson.M {
	return bson.M{
		"published": true,
		"variants":  bson.M{"$elemMatch": bson.M{"hidden": bson.M{"$ne": true}}},
	}
}

// publicStages strips what the storefront must never get from the database:
// hidden variants and the materials used.
func publicStages() bson.A {
	return bson.A{
		bson.M{"$project": bson.M{"variants.material_usage": 0}},
		bson.M{"$set": bson.M{"variants": bson.M{"$filter": bson.M{
			"input": "$variants",
			"as":    "v",
			"cond":  bson.M{"$ne": bson.A{"$$v.hidden", true}},
		}}}},
	}
}

func (r *repository) FindPublishedProducts(ctx context.Context, filter product.CatalogFilter, page product.Page) ([]product.Product, int, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	page = page.Normalized()

	match := publishedMatch()
	if filter.Category != "" {
		match["category"] = filter.Category
	}
	if filter.FeaturedOnly {
		match["featured"] = true
	}

	var sort bson.D
	if filter.Query != "" {
		match["$text"] = bson.M{"$search": filter.Query}
		sort = bson.D{{Key: "score", Value: bson.M{"$meta": "textScore"}}, {Key: "_id", Value: -1}}
	} else {
		sort = bson.D{{Key: "featured", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}
	}

	total, err := r.productsColl.CountDocuments(ctx, match)
	if err != nil {
		return nil, 0, err
	}

	pipeline := bson.A{
		bson.M{"$match": match},
		bson.M{"$sort": sort},
		bson.M{"$skip": page.Skip()},
		bson.M{"$limit": page.Size},
	}
	pipeline = append(pipeline, publicStages()...)

	cur, err := r.productsColl.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, 0, err
	}

	prods := []product.Product{}
	if err := cur.All(ctx, &prods); err != nil {
		return nil, 0, err
	}

	return prods, int(total), nil
}

func (r *repository) GetPublishedProductBySlug(ctx context.Context, slug string) (*product.Product, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	match := publishedMatch()
	match["$or"] = bson.A{bson.M{"slug": slug}, bson.M{"slug_history": slug}}

	pipeline := bson.A{
		bson.M{"$match": match},
		// Prefer a product whose current slug matches over one that used it
		// before.
		bson.M{"$set": bson.M{"_current": bson.M{"$eq": bson.A{"$slug", slug}}}},
		bson.M{"$sort": bson.D{{Key: "_current", Value: -1}}},
		bson.M{"$limit": 1},
		bson.M{"$unset": "_current"},
	}
	pipeline = append(pipeline, publicStages()...)

	cur, err := r.productsColl.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}

	prods := []product.Product{}
	if err := cur.All(ctx, &prods); err != nil {
		return nil, err
	}
	if len(prods) == 0 {
		return nil, errs.ErrDocumentNotFound
	}
	return &prods[0], nil
}

func (r *repository) GetPublishedCategories(ctx context.Context) ([]product.CategorySummary, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	pipeline := bson.A{
		bson.M{"$match": publishedMatch()},
		bson.M{"$sort": bson.D{{Key: "featured", Value: -1}, {Key: "created_at", Value: -1}}},
		bson.M{"$group": bson.M{
			"_id":    "$category",
			"count":  bson.M{"$sum": 1},
			"images": bson.M{"$first": "$images"},
		}},
		bson.M{"$sort": bson.D{{Key: "count", Value: -1}, {Key: "_id", Value: 1}}},
	}

	cur, err := r.productsColl.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}

	var rows []struct {
		Category product.CategoryEnum `bson:"_id"`
		Count    int                  `bson:"count"`
		Images   []product.Image      `bson:"images"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}

	out := make([]product.CategorySummary, 0, len(rows))
	for _, row := range rows {
		p := product.Product{Images: row.Images}
		cover, _ := p.CoverImage()
		out = append(out, product.CategorySummary{Category: row.Category, Count: row.Count, Cover: cover})
	}
	return out, nil
}

func (r *repository) UpdateProductImages(ctx context.Context, id string, images []product.Image, variantImages map[string][]product.Image) (*product.Product, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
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

	return r.GetProductByID(ctx, id)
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

func (r *repository) CreateProduct(ctx context.Context, prod *product.Product, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	assignVariantIDs(prod)
	doc, err := InsertStruct(ctx, r.productsColl, prod, bsonutils.WithObjectID("variants._id"))
	if err != nil {
		return nil, err
	}

	return r.GetProductByID(ctx, doc.ID, options...)
}

func (r *repository) UpdateProductByID(ctx context.Context, id string, prod *product.Product, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	assignVariantIDs(prod)
	doc, err := UpdateStructByID(ctx, r.productsColl, id, prod, bsonutils.WithObjectID("variants._id"))
	if err != nil {
		return nil, err
	}

	return r.GetProductByID(ctx, doc.ID, options...)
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

func (r *repository) GetProductsByVariantIDs(ctx context.Context, variantIDs []string) ([]product.Product, error) {
	if len(variantIDs) == 0 {
		return []product.Product{}, nil
	}
	objIDs := make(bson.A, 0, len(variantIDs))
	for _, id := range variantIDs {
		objID, err := primitive.ObjectIDFromHex(id)
		if err != nil {
			// An unknown id just resolves to nothing.
			continue
		}
		objIDs = append(objIDs, objID)
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return PopulateAggregation[product.Product](ctx, r.productsColl, bson.A{
		bson.M{"$match": bson.M{"variants._id": bson.M{"$in": objIDs}}},
		bson.M{"$project": bson.M{"variants.material_usage": 0}},
	})
}

func (r *repository) DecrementVariantStock(ctx context.Context, variantID string, qty int) error {
	return r.incVariantStock(ctx, variantID, -qty, bson.M{"$gte": qty})
}

func (r *repository) IncrementVariantStock(ctx context.Context, variantID string, qty int) error {
	return r.incVariantStock(ctx, variantID, qty, nil)
}

// incVariantStock adds delta to an in-stock variant's stock. With
// stockFilter, the variant's stock_qty must also match it (e.g. $gte the
// amount taken), making the check and the update one atomic operation.
func (r *repository) incVariantStock(ctx context.Context, variantID string, delta int, stockFilter bson.M) error {
	objID, err := primitive.ObjectIDFromHex(variantID)
	if err != nil {
		return errs.ErrInvalidID
	}

	elem := bson.M{"_id": objID, "stock_mode": product.InStock}
	if stockFilter != nil {
		elem["stock_qty"] = stockFilter
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	res, err := r.productsColl.UpdateOne(ctx,
		bson.M{"variants": bson.M{"$elemMatch": elem}},
		bson.M{
			"$inc": bson.M{"variants.$.stock_qty": delta},
			"$set": bson.M{"updated_at": time.Now()},
		})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		if stockFilter != nil {
			return product.ErrOutOfStock
		}
		return errs.ErrDocumentNotFound
	}
	return nil
}
