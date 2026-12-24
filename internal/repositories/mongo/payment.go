package mongo

import (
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

func (r *repository) CreatePayment(p *payment.Payment) (*payment.Payment, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return InsertStruct(ctx, r.paymentsColl, p, paymentObjectIDKeys...)
}

func (r *repository) GetPaymentByID(id string) (*payment.Payment, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return GetByID[payment.Payment](ctx, r.paymentsColl, id)
}

func (r *repository) GetPaymentsByOrderID(orderID string) ([]payment.Payment, error) {
	objID, err := primitive.ObjectIDFromHex(orderID)
	if err != nil {
		return nil, errs.ErrInvalidID
	}

	ctx, cancel := r.newCtx()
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

func (r *repository) UpdatePayment(p *payment.Payment) (*payment.Payment, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return UpdateStructByID(ctx, r.paymentsColl, p.ID, p, paymentObjectIDKeys...)
}
