// Package mongo is for implementation of the repository for mongo database
package mongo

import (
	"context"
	"log"
	"time"

	"github.com/omareloui/odinls/config"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"
	"go.uber.org/zap"

	"github.com/omareloui/odinls/internal/logger"
	r "github.com/omareloui/odinls/internal/repositories"
)

const (
	usersCollectionName     = "users"
	clientsCollectionName   = "clients"
	countersCollectionName  = "counters"
	productsCollectionName  = "products"
	ordersCollectionName    = "orders"
	materialsCollectionName = "materials"
	suppliersCollectionName = "suppliers"
	settingsCollectionName  = "settings"
	cartsCollectionName     = "carts"
	shippingCollectionName  = "shipping_zones"
	paymentsCollectionName  = "payments"
	userTokensCollName      = "user_tokens"
	customRequestsCollName  = "custom_requests"
)

type repository struct {
	client  *mongo.Client
	timeout time.Duration
	db      *mongo.Database

	usersColl     *mongo.Collection
	clientsColl   *mongo.Collection
	countersColl  *mongo.Collection
	productsColl  *mongo.Collection
	ordersColl    *mongo.Collection
	materialsColl *mongo.Collection
	suppliersColl *mongo.Collection
	settingsColl  *mongo.Collection
	cartsColl     *mongo.Collection
	shippingColl  *mongo.Collection
	// userTokensColl holds one-time email tokens (verification, reset).
	userTokensColl     *mongo.Collection
	customRequestsColl *mongo.Collection
	paymentsColl       *mongo.Collection
}

func (r *repository) newCtx() (context.Context, context.CancelFunc) {
	l := logger.Get().With(zap.String("space", "REPOSITORY"))
	return context.WithTimeout(logger.WithContext(context.Background(), l), r.timeout)
}

func newMongoClient(mongoURL string, mongoTimeout int) (*mongo.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(mongoTimeout)*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(mongoURL).SetAuth(config.GetMongoCred()))
	if err != nil {
		return nil, err
	}
	err = client.Ping(ctx, readpref.Primary())
	if err != nil {
		return nil, err
	}
	return client, err
}

func createIndex(coll *mongo.Collection, idxModel mongo.IndexModel) {
	_, err := coll.Indexes().CreateOne(context.Background(), idxModel)
	if err != nil {
		log.Fatalf("error creating an index for the %s collection: %v\n", coll.Name(), err)
	}
}

func NewRepository(mongoURL, dbName string, mongoTimeout int) (r.Repository, error) {
	repo := &repository{timeout: time.Duration(mongoTimeout) * time.Second}
	client, err := newMongoClient(mongoURL, mongoTimeout)
	if err != nil {
		return nil, err
	}
	repo.client = client
	repo.db = client.Database(dbName)

	repo.usersColl = repo.db.Collection(usersCollectionName)
	createIndex(repo.usersColl, mongo.IndexModel{Keys: bson.D{{Key: "username", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.usersColl, mongo.IndexModel{Keys: bson.D{{Key: "email", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.usersColl, mongo.IndexModel{
		Keys:    bson.D{{Key: "oauth_provider", Value: 1}, {Key: "oauth_id", Value: 1}},
		Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"oauth_id": bson.M{"$type": "string"}}),
	})

	repo.clientsColl = repo.db.Collection(clientsCollectionName)
	createIndex(repo.clientsColl, mongo.IndexModel{Keys: bson.D{{Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.clientsColl, mongo.IndexModel{Keys: bson.D{{Key: "user", Value: 1}}})

	repo.materialsColl = repo.db.Collection(materialsCollectionName)
	createIndex(repo.materialsColl, mongo.IndexModel{Keys: bson.D{{Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)})

	repo.suppliersColl = repo.db.Collection(suppliersCollectionName)
	createIndex(repo.suppliersColl, mongo.IndexModel{Keys: bson.D{{Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)})

	repo.countersColl = repo.db.Collection(countersCollectionName)
	repo.settingsColl = repo.db.Collection(settingsCollectionName)

	repo.productsColl = repo.db.Collection(productsCollectionName)
	createIndex(repo.productsColl, mongo.IndexModel{Keys: bson.D{{Key: "variants._id", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.productsColl, mongo.IndexModel{Keys: bson.D{{Key: "slug", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.productsColl, mongo.IndexModel{Keys: bson.D{{Key: "slug_history", Value: 1}}})
	createIndex(repo.productsColl, mongo.IndexModel{Keys: bson.D{{Key: "name", Value: "text"}, {Key: "description", Value: "text"}}})
	createIndex(repo.productsColl, mongo.IndexModel{Keys: bson.D{{Key: "published", Value: 1}, {Key: "category", Value: 1}}})

	repo.ordersColl = repo.db.Collection(ordersCollectionName)
	createIndex(repo.ordersColl, mongo.IndexModel{Keys: bson.D{{Key: "ref", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.ordersColl, mongo.IndexModel{Keys: bson.D{{Key: "client", Value: 1}}})
	createIndex(repo.ordersColl, mongo.IndexModel{Keys: bson.D{{Key: "items._id", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.ordersColl, mongo.IndexModel{
		Keys:    bson.D{{Key: "client", Value: 1}, {Key: "checkout_token", Value: 1}},
		Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"checkout_token": bson.M{"$type": "string"}}),
	})
	createIndex(repo.ordersColl, mongo.IndexModel{Keys: bson.D{{Key: "source", Value: 1}, {Key: "deposit.status", Value: 1}}})

	repo.cartsColl = repo.db.Collection(cartsCollectionName)
	createIndex(repo.cartsColl, mongo.IndexModel{Keys: bson.D{{Key: "user_id", Value: 1}}, Options: options.Index().SetUnique(true)})

	repo.shippingColl = repo.db.Collection(shippingCollectionName)

	repo.userTokensColl = repo.db.Collection(userTokensCollName)
	createIndex(repo.userTokensColl, mongo.IndexModel{Keys: bson.D{{Key: "kind", Value: 1}, {Key: "hash", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.userTokensColl, mongo.IndexModel{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "kind", Value: 1}, {Key: "created_at", Value: -1}}})
	// Mongo drops expired tokens by itself.
	createIndex(repo.userTokensColl, mongo.IndexModel{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)})

	repo.customRequestsColl = repo.db.Collection(customRequestsCollName)
	createIndex(repo.customRequestsColl, mongo.IndexModel{Keys: bson.D{{Key: "ref", Value: 1}}, Options: options.Index().SetUnique(true)})
	createIndex(repo.customRequestsColl, mongo.IndexModel{Keys: bson.D{{Key: "user", Value: 1}, {Key: "created_at", Value: -1}}})
	createIndex(repo.customRequestsColl, mongo.IndexModel{Keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: -1}}})

	repo.paymentsColl = repo.db.Collection(paymentsCollectionName)
	createIndex(repo.paymentsColl, mongo.IndexModel{Keys: bson.D{{Key: "order", Value: 1}, {Key: "created_at", Value: -1}}})
	// A provider's payment can only ever count once.
	createIndex(repo.paymentsColl, mongo.IndexModel{
		Keys:    bson.D{{Key: "provider", Value: 1}, {Key: "provider_ref", Value: 1}},
		Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"provider_ref": bson.M{"$type": "string"}}),
	})

	return repo, nil
}
