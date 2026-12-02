package repo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"bmath/internal/db"
	"bmath/internal/models"
)

type Groups struct {
	c *mongo.Collection
}

func NewGroups(d *mongo.Database) *Groups {
	return &Groups{c: d.Collection(db.CollGroups)}
}

func (r *Groups) Create(ctx context.Context, name string) (*models.Group, error) {
	g := &models.Group{ID: bson.NewObjectID(), Name: name, CreatedAt: time.Now().UTC()}
	if _, err := r.c.InsertOne(ctx, g); err != nil {
		return nil, wrap(err)
	}
	return g, nil
}

// List возвращает группы по алфавиту (с русской сортировкой: «6А» < «6Б» < «10А»).
func (r *Groups) List(ctx context.Context) ([]models.Group, error) {
	opts := options.Find().
		SetSort(bson.M{"name": 1}).
		SetCollation(&options.Collation{Locale: "ru", NumericOrdering: true})
	cur, err := r.c.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, err
	}
	var groups []models.Group
	if err := cur.All(ctx, &groups); err != nil {
		return nil, err
	}
	return groups, nil
}

func (r *Groups) ByID(ctx context.Context, id bson.ObjectID) (*models.Group, error) {
	var g models.Group
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&g); err != nil {
		return nil, wrap(err)
	}
	return &g, nil
}

func (r *Groups) Rename(ctx context.Context, id bson.ObjectID, name string) error {
	res, err := r.c.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"name": name}})
	if err != nil {
		return wrap(err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Groups) Delete(ctx context.Context, id bson.ObjectID) error {
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Groups) Count(ctx context.Context) (int64, error) {
	return r.c.CountDocuments(ctx, bson.M{})
}
