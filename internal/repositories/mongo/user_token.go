package mongo

import (
	"context"
	"errors"
	"time"

	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (r *repository) SetUserEmailVerified(ctx context.Context, id string) (*user.User, error) {
	return r.setUserFields(ctx, id, bson.M{"email_verified": true})
}

func (r *repository) CreateUserToken(ctx context.Context, t *user.Token) (*user.Token, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return InsertStruct(ctx, r.userTokensColl, t)
}

// liveToken matches the unexpired token of kind with hash.
func liveToken(kind user.TokenKind, hash string) bson.M {
	return bson.M{"kind": kind, "hash": hash, "expires_at": bson.M{"$gt": time.Now()}}
}

func (r *repository) GetUserToken(ctx context.Context, kind user.TokenKind, hash string) (*user.Token, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetOne[user.Token](ctx, r.userTokensColl, liveToken(kind, hash))
}

func (r *repository) GetLatestUserToken(ctx context.Context, userID string, kind user.TokenKind) (*user.Token, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	t := new(user.Token)
	err := r.userTokensColl.FindOne(ctx,
		bson.M{"user_id": userID, "kind": kind},
		options.FindOne().SetSort(bson.D{{Key: "created_at", Value: -1}}),
	).Decode(t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errs.ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (r *repository) ConsumeUserToken(ctx context.Context, kind user.TokenKind, hash string) (*user.Token, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	t := new(user.Token)
	err := r.userTokensColl.FindOneAndDelete(ctx, liveToken(kind, hash)).Decode(t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errs.ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (r *repository) DeleteUserTokens(ctx context.Context, userID string, kind user.TokenKind) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	_, err := r.userTokensColl.DeleteMany(ctx, bson.M{"user_id": userID, "kind": kind})
	return err
}
