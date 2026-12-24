package mongo

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var paymentObjectIDKeys = []bsonutils.OptsFunc{
	bsonutils.WithObjectID("order"),
}

func (r *repository) CreatePayment(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return InsertStruct(ctx, r.paymentsColl, p, paymentObjectIDKeys...)
}

func (r *repository) GetPaymentByID(ctx context.Context, id string) (*payment.Payment, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetByID[payment.Payment](ctx, r.paymentsColl, id)
}

func (r *repository) GetPaymentsByOrderID(ctx context.Context, orderID string) ([]payment.Payment, error) {
	objID, err := primitive.ObjectIDFromHex(orderID)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	cur, err := r.paymentsColl.Find(ctx, bson.M{"order": objID},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}))
	if err != nil {
		return nil, err
	}
	out := []payment.Payment{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *repository) UpdatePayment(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return UpdateStructByID(ctx, r.paymentsColl, p.ID, p, paymentObjectIDKeys...)
}
