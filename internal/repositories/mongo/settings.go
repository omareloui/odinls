package mongo

import (
	"github.com/omareloui/odinls/internal/application/core/settings"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (r *repository) GetStoreSettings() (*settings.StoreSettings, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	return GetOne[settings.StoreSettings](ctx, r.settingsColl, bson.M{"_id": settings.StoreDocID})
}

func (r *repository) UpsertStoreSettings(s *settings.StoreSettings) (*settings.StoreSettings, error) {
	ctx, cancel := r.newCtx()
	defer cancel()

	s.ID = settings.StoreDocID
	_, err := r.settingsColl.ReplaceOne(ctx, bson.M{"_id": settings.StoreDocID}, s, options.Replace().SetUpsert(true))
	if err != nil {
		return nil, err
	}

	return GetOne[settings.StoreSettings](ctx, r.settingsColl, bson.M{"_id": settings.StoreDocID})
}
