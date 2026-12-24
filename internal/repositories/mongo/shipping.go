package mongo

import (
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (r *repository) GetShippingZones() ([]shipping.Zone, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return Get[shipping.Zone](ctx, r.shippingColl, nil)
}

func (r *repository) GetShippingZone(gov shipping.Governorate) (*shipping.Zone, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return GetOne[shipping.Zone](ctx, r.shippingColl, bson.M{"_id": gov})
}

func (r *repository) UpsertShippingZone(z *shipping.Zone) (*shipping.Zone, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	_, err := r.shippingColl.ReplaceOne(ctx, bson.M{"_id": z.Governorate}, z, options.Replace().SetUpsert(true))
	if err != nil {
		return nil, err
	}
	return GetOne[shipping.Zone](ctx, r.shippingColl, bson.M{"_id": z.Governorate})
}
