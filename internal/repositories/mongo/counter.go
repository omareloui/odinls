package mongo

import (
	"fmt"
	"time"

	"github.com/omareloui/odinls/internal/application/core/counter"
	"github.com/omareloui/odinls/internal/logger"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.uber.org/zap"
)

const amountToIncrement = 1

// increment atomically increments field on the (single) counters document,
// creating it on first use, and returns the updated counter.
func (r *repository) increment(field string) (*counter.Counter, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	now := time.Now()
	update := bson.M{
		"$inc":         bson.M{field: amountToIncrement},
		"$set":         bson.M{"updated_at": now},
		"$setOnInsert": bson.M{"created_at": now},
	}
	opts := options.FindOneAndUpdate().
		SetUpsert(true).
		SetReturnDocument(options.After)

	cntr := new(counter.Counter)
	if err := r.countersColl.FindOneAndUpdate(ctx, bson.M{}, update, opts).Decode(cntr); err != nil {
		logger.FromCtx(ctx).Error("error incrementing the counter", zap.String("field", field), zap.Error(err))
		return nil, err
	}
	return cntr, nil
}

func (r *repository) AddOneToProduct(category string) (uint8, error) {
	cntr, err := r.increment(fmt.Sprintf("products_codes.%s", category))
	if err != nil {
		return 0, err
	}
	return cntr.ProductsCodes[category], nil
}

func (r *repository) AddOneToOrder() (uint, error) {
	cntr, err := r.increment("orders_number")
	if err != nil {
		return 0, err
	}
	return cntr.OrdersNumber, nil
}
