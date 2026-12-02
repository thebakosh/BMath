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

type Topics struct {
	c *mongo.Collection
}

func NewTopics(d *mongo.Database) *Topics {
	return &Topics{c: d.Collection(db.CollTopics)}
}

func (r *Topics) Create(ctx context.Context, t *models.Topic) error {
	now := time.Now().UTC()
	t.ID = bson.NewObjectID()
	t.CreatedAt, t.UpdatedAt = now, now
	_, err := r.c.InsertOne(ctx, t)
	return wrap(err)
}

func (r *Topics) Update(ctx context.Context, t *models.Topic) error {
	res, err := r.c.UpdateOne(ctx, bson.M{"_id": t.ID}, bson.M{"$set": bson.M{
		"title":       t.Title,
		"description": t.Description,
		"grade":       t.Grade,
		"order":       t.Order,
		"published":   t.Published,
		"updatedAt":   time.Now().UTC(),
	}})
	if err != nil {
		return wrap(err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Topics) ByID(ctx context.Context, id bson.ObjectID) (*models.Topic, error) {
	var t models.Topic
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&t); err != nil {
		return nil, wrap(err)
	}
	return &t, nil
}

// List возвращает темы в порядке показа: по классу, затем по полю order.
// onlyPublished — только опубликованные (для учеников).
func (r *Topics) List(ctx context.Context, onlyPublished bool) ([]models.Topic, error) {
	filter := bson.M{}
	if onlyPublished {
		filter["published"] = true
	}
	opts := options.Find().SetSort(bson.D{
		{Key: "grade", Value: 1}, {Key: "order", Value: 1}, {Key: "_id", Value: 1},
	})
	cur, err := r.c.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var topics []models.Topic
	if err := cur.All(ctx, &topics); err != nil {
		return nil, err
	}
	return topics, nil
}

// NextOrder — номер для новой темы в конце списка своего класса.
func (r *Topics) NextOrder(ctx context.Context, grade int) (int, error) {
	opts := options.FindOne().SetSort(bson.M{"order": -1}).SetProjection(bson.M{"order": 1})
	var t models.Topic
	err := r.c.FindOne(ctx, bson.M{"grade": grade}, opts).Decode(&t)
	if err == mongo.ErrNoDocuments {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	return t.Order + 1, nil
}

func (r *Topics) Delete(ctx context.Context, id bson.ObjectID) error {
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Topics) Count(ctx context.Context) (int64, error) {
	return r.c.CountDocuments(ctx, bson.M{})
}
