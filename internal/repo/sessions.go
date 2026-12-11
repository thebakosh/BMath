package repo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"bmath/internal/db"
	"bmath/internal/models"
)

type Sessions struct {
	c *mongo.Collection
}

func NewSessions(d *mongo.Database) *Sessions {
	return &Sessions{c: d.Collection(db.CollSessions)}
}

func (r *Sessions) Create(ctx context.Context, s *models.Session) error {
	_, err := r.c.InsertOne(ctx, s)
	return wrap(err)
}

// Get возвращает действующую сессию. TTL-индекс удаляет истёкшие не мгновенно,
// поэтому срок дополнительно проверяется в запросе.
func (r *Sessions) Get(ctx context.Context, id string) (*models.Session, error) {
	var s models.Session
	filter := bson.M{"_id": id, "expiresAt": bson.M{"$gt": time.Now().UTC()}}
	if err := r.c.FindOne(ctx, filter).Decode(&s); err != nil {
		return nil, wrap(err)
	}
	return &s, nil
}

func (r *Sessions) Delete(ctx context.Context, id string) error {
	_, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

// DeleteByUser завершает все сессии пользователя, кроме exceptID (может быть пустым).
func (r *Sessions) DeleteByUser(ctx context.Context, userID bson.ObjectID, exceptID string) error {
	filter := bson.M{"userId": userID}
	if exceptID != "" {
		filter["_id"] = bson.M{"$ne": exceptID}
	}
	_, err := r.c.DeleteMany(ctx, filter)
	return err
}
