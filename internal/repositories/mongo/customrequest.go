package mongo

import (
	"context"
	"errors"
	"time"

	"github.com/omareloui/odinls/internal/application/core/customrequest"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.uber.org/zap"
)

var customRequestObjectIDKeys = []bsonutils.OptsFunc{
	bsonutils.WithObjectID("user"),
	bsonutils.WithObjectID("client"),
	bsonutils.WithObjectID("order"),
}

func (r *repository) CreateRequest(ctx context.Context, req *customrequest.CustomRequest) (*customrequest.CustomRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return InsertStruct(ctx, r.customRequestsColl, req, customRequestObjectIDKeys...)
}

func (r *repository) GetRequestByID(ctx context.Context, id string) (*customrequest.CustomRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetByID[customrequest.CustomRequest](ctx, r.customRequestsColl, id)
}

func (r *repository) GetRequestByRef(ctx context.Context, ref string) (*customrequest.CustomRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetOne[customrequest.CustomRequest](ctx, r.customRequestsColl, bson.M{"ref": ref})
}

func (r *repository) GetRequests(ctx context.Context, status customrequest.StatusEnum) ([]customrequest.CustomRequest, error) {
	filter := bson.M{}
	if status != "" {
		filter["status"] = status
	}
	return r.findRequests(ctx, filter)
}

func (r *repository) GetRequestsByUserID(ctx context.Context, userID string) ([]customrequest.CustomRequest, error) {
	objID, err := primitive.ObjectIDFromHex(userID)
	if err != nil {
		return nil, errs.ErrInvalidID
	}
	return r.findRequests(ctx, bson.M{"user": objID})
}

func (r *repository) findRequests(ctx context.Context, filter bson.M) ([]customrequest.CustomRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	cur, err := r.customRequestsColl.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	out := []customrequest.CustomRequest{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *repository) UpdateRequest(ctx context.Context, req *customrequest.CustomRequest, prevUpdatedAt time.Time) (*customrequest.CustomRequest, error) {
	objID, err := primitive.ObjectIDFromHex(req.ID)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	doc, err := bsonutils.NewBsonUtils().MarshalUpdateBsonD(req, customRequestObjectIDKeys...)
	if err != nil {
		logger.FromCtx(ctx).Error("marshaling a custom request", zap.String("id", req.ID), zap.Error(err))
		return nil, err
	}

	// Only when nobody changed it since it was read.
	res, err := r.customRequestsColl.UpdateOne(ctx,
		bson.M{"_id": objID, "updated_at": prevUpdatedAt},
		bson.M{"$set": doc})
	if err != nil {
		return nil, err
	}
	if res.MatchedCount == 0 {
		if _, gerr := GetByID[customrequest.CustomRequest](ctx, r.customRequestsColl, req.ID); errors.Is(gerr, errs.ErrDocumentNotFound) {
			return nil, gerr
		}
		return nil, customrequest.ErrConflict
	}
	return GetByID[customrequest.CustomRequest](ctx, r.customRequestsColl, req.ID)
}

func (r *repository) AddRequestMessage(ctx context.Context, id string, m customrequest.Message) (*customrequest.CustomRequest, error) {
	objID, err := primitive.ObjectIDFromHex(id)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	msg := bson.M{
		"id": m.ID, "author": m.AuthorID, "author_name": m.AuthorName,
		"from_staff": m.FromStaff, "body": m.Body, "created_at": m.CreatedAt,
	}
	err = r.customRequestsColl.FindOneAndUpdate(ctx,
		bson.M{"_id": objID},
		bson.M{"$push": bson.M{"messages": msg}, "$set": bson.M{"updated_at": time.Now()}},
	).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errs.ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	return GetByID[customrequest.CustomRequest](ctx, r.customRequestsColl, id)
}
