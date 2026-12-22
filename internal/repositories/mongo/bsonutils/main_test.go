package bsonutils_test

import (
	"testing"

	"github.com/omareloui/odinls/internal/repositories/mongo/bsonutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type snapshot struct {
	Product string `bson:"product,omitempty"`
}

type item struct {
	ID        string   `bson:"_id,omitempty"`
	Craftsman string   `bson:"craftsman,omitempty"`
	Snapshot  snapshot `bson:"snapshot"`
}

type doc struct {
	Client string `bson:"client"`
	Items  []item `bson:"items"`
}

func get(d bson.D, key string) any {
	for _, e := range d {
		if e.Key == key {
			return e.Value
		}
	}
	return nil
}

func TestMarshalBsonDObjectIDs(t *testing.T) {
	const (
		clientID = "665dbe5ac352603c7e73fa5e"
		prodID   = "665dbe5ac352603c7e73fa5f"
		itemID   = "665dbe5ac352603c7e73fa60"
	)
	bu := bsonutils.NewBsonUtils()

	t.Run("converts top level, array and nested-in-array keys, skips missing", func(t *testing.T) {
		d, err := bu.MarshalBsonD(&doc{
			Client: clientID,
			Items: []item{
				{ID: itemID, Snapshot: snapshot{Product: prodID}},
				{Snapshot: snapshot{Product: prodID}},
			},
		},
			bsonutils.WithObjectID("client"),
			bsonutils.WithObjectID("missing"),
			bsonutils.WithObjectID("items._id"),
			bsonutils.WithObjectID("items.craftsman"),
			bsonutils.WithObjectID("items.snapshot.product"),
		)
		require.NoError(t, err)

		assert.Equal(t, mustOID(t, clientID), get(d, "client"))

		items := get(d, "items").(bson.A)
		first := items[0].(bson.D)
		assert.Equal(t, mustOID(t, itemID), get(first, "_id"))
		assert.Equal(t, mustOID(t, prodID), get(get(first, "snapshot").(bson.D), "product"))

		second := items[1].(bson.D)
		assert.Nil(t, get(second, "_id"))
		assert.Equal(t, mustOID(t, prodID), get(get(second, "snapshot").(bson.D), "product"))
	})

	t.Run("invalid id fails", func(t *testing.T) {
		_, err := bu.MarshalBsonD(&doc{Client: "nope"}, bsonutils.WithObjectID("client"))
		assert.Error(t, err)
	})
}

func mustOID(t *testing.T, hex string) primitive.ObjectID {
	t.Helper()
	id, err := primitive.ObjectIDFromHex(hex)
	require.NoError(t, err)
	return id
}
