package mongo

import (
	"context"
	"time"

	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
)

func (r *repository) GetUsers(ctx context.Context) ([]user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetAll[user.User](ctx, r.usersColl)
}

func (r *repository) GetUsersByIDs(ctx context.Context, ids []string) ([]user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetByIDs[user.User](ctx, r.usersColl, ids)
}

func (r *repository) GetUser(ctx context.Context, id string) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetByID[user.User](ctx, r.usersColl, id)
}

func (r *repository) GetUserByEmailOrUsernameFromUser(ctx context.Context, usr *user.User) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	filter := bson.M{
		"$or": bson.A{
			bson.M{"email": usr.Email},
			bson.M{"username": usr.Username},
		},
	}

	u, err := GetOne[user.User](ctx, r.usersColl, filter)
	if err != nil {
		return nil, err
	}

	return u, nil
}

func (r *repository) GetUserByEmailOrUsername(ctx context.Context, emailOrUsername string) (*user.User, error) {
	u := &user.User{Email: emailOrUsername, Username: emailOrUsername}
	return r.GetUserByEmailOrUsernameFromUser(ctx, u)
}

func (r *repository) CreateUser(ctx context.Context, u *user.User) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return InsertStruct(ctx, r.usersColl, u)
}

func (r *repository) UpdateUserByID(ctx context.Context, id string, u *user.User) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return UpdateStructByID(ctx, r.usersColl, id, u,
		bsonutils.WithFieldToRemove("password"))
}

func (r *repository) UnsetCraftsmanByID(ctx context.Context, id string) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	update := bson.M{
		"$unset": bson.M{"craftsman": ""},
		"$set":   bson.M{"updated_at": time.Now()},
	}

	return UpdateByID[user.User](ctx, r.usersColl, id, update)
}

func (r *repository) GetUserByOAuth(ctx context.Context, provider user.OAuthProvider, subject string) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetOne[user.User](ctx, r.usersColl, bson.M{"oauth_provider": provider, "oauth_id": subject})
}

func (r *repository) LinkUserOAuth(ctx context.Context, id string, provider user.OAuthProvider, subject, picture string) (*user.User, error) {
	fields := bson.M{
		"oauth_provider": provider,
		"oauth_id":       subject,
		"email_verified": true,
	}
	if picture != "" {
		fields["picture_url"] = picture
	}
	return r.setUserFields(ctx, id, fields)
}

func (r *repository) UpdateUserProfile(ctx context.Context, id string, name user.Name, phone string) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	update := bson.M{"$set": bson.M{"name": name, "updated_at": time.Now()}}
	if phone == "" {
		update["$unset"] = bson.M{"phone": ""}
	} else {
		update["$set"].(bson.M)["phone"] = phone
	}
	return UpdateByID[user.User](ctx, r.usersColl, id, update)
}

func (r *repository) SetUserPassword(ctx context.Context, id, hash string) (*user.User, error) {
	return r.setUserFields(ctx, id, bson.M{"password": hash})
}

func (r *repository) setUserFields(ctx context.Context, id string, fields bson.M) (*user.User, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	fields["updated_at"] = time.Now()
	return UpdateByID[user.User](ctx, r.usersColl, id, bson.M{"$set": fields})
}
