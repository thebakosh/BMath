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

type Tasks struct {
	c *mongo.Collection
}

func NewTasks(d *mongo.Database) *Tasks {
	return &Tasks{c: d.Collection(db.CollTasks)}
}

func (r *Tasks) Create(ctx context.Context, t *models.Task) error {
	now := time.Now().UTC()
	t.ID = bson.NewObjectID()
	t.CreatedAt, t.UpdatedAt = now, now
	_, err := r.c.InsertOne(ctx, t)
	return wrap(err)
}

func (r *Tasks) Update(ctx context.Context, t *models.Task) error {
	res, err := r.c.UpdateOne(ctx, bson.M{"_id": t.ID, "topicId": t.TopicID}, bson.M{"$set": bson.M{
		"statement":  t.Statement,
		"answerType": t.AnswerType,
		"answers":    t.Answers,
		"order":      t.Order,
		"published":  t.Published,
		"updatedAt":  time.Now().UTC(),
	}})
	if err != nil {
		return wrap(err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// ByID ищет задачу внутри конкретной темы (чтобы URL с чужой темой не работал).
func (r *Tasks) ByID(ctx context.Context, topicID, id bson.ObjectID) (*models.Task, error) {
	var t models.Task
	if err := r.c.FindOne(ctx, bson.M{"_id": id, "topicId": topicID}).Decode(&t); err != nil {
		return nil, wrap(err)
	}
	return &t, nil
}

// ByIDAny ищет задачу только по id (для проверки ответа, где тема заранее неизвестна).
func (r *Tasks) ByIDAny(ctx context.Context, id bson.ObjectID) (*models.Task, error) {
	var t models.Task
	if err := r.c.FindOne(ctx, bson.M{"_id": id}).Decode(&t); err != nil {
		return nil, wrap(err)
	}
	return &t, nil
}

// ListByTopic — задачи темы по порядку. onlyPublished — только опубликованные.
func (r *Tasks) ListByTopic(ctx context.Context, topicID bson.ObjectID, onlyPublished bool) ([]models.Task, error) {
	filter := bson.M{"topicId": topicID}
	if onlyPublished {
		filter["published"] = true
	}
	opts := options.Find().SetSort(bson.D{{Key: "order", Value: 1}, {Key: "_id", Value: 1}})
	cur, err := r.c.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var tasks []models.Task
	if err := cur.All(ctx, &tasks); err != nil {
		return nil, err
	}
	return tasks, nil
}

// TaskCounts — сколько задач в теме всего и сколько опубликовано.
type TaskCounts struct {
	Total     int `bson:"total"`
	Published int `bson:"published"`
}

func (r *Tasks) CountByTopic(ctx context.Context) (map[bson.ObjectID]TaskCounts, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$group", Value: bson.M{
			"_id":       "$topicId",
			"total":     bson.M{"$sum": 1},
			"published": bson.M{"$sum": bson.M{"$cond": bson.A{"$published", 1, 0}}},
		}}},
	}
	cur, err := r.c.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         bson.ObjectID `bson:"_id"`
		TaskCounts `bson:",inline"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[bson.ObjectID]TaskCounts, len(rows))
	for _, row := range rows {
		out[row.ID] = row.TaskCounts
	}
	return out, nil
}

// NextOrder — номер для новой задачи в конце темы.
func (r *Tasks) NextOrder(ctx context.Context, topicID bson.ObjectID) (int, error) {
	opts := options.FindOne().SetSort(bson.M{"order": -1}).SetProjection(bson.M{"order": 1})
	var t models.Task
	err := r.c.FindOne(ctx, bson.M{"topicId": topicID}, opts).Decode(&t)
	if err == mongo.ErrNoDocuments {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	return t.Order + 1, nil
}

func (r *Tasks) SetOrder(ctx context.Context, id bson.ObjectID, order int) error {
	_, err := r.c.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"order": order}})
	return err
}

func (r *Tasks) Delete(ctx context.Context, topicID, id bson.ObjectID) error {
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id, "topicId": topicID})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Tasks) DeleteByTopic(ctx context.Context, topicID bson.ObjectID) (int64, error) {
	res, err := r.c.DeleteMany(ctx, bson.M{"topicId": topicID})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

func (r *Tasks) Count(ctx context.Context) (int64, error) {
	return r.c.CountDocuments(ctx, bson.M{})
}

// ListByTopics — задачи нескольких тем, по теме и порядку.
func (r *Tasks) ListByTopics(ctx context.Context, topicIDs []bson.ObjectID, onlyPublished bool) ([]models.Task, error) {
	filter := bson.M{"topicId": bson.M{"$in": topicIDs}}
	if onlyPublished {
		filter["published"] = true
	}
	return r.find(ctx, filter)
}

// ByIDs — задачи по списку id (в любом порядке).
func (r *Tasks) ByIDs(ctx context.Context, ids []bson.ObjectID) ([]models.Task, error) {
	return r.find(ctx, bson.M{"_id": bson.M{"$in": ids}})
}

func (r *Tasks) find(ctx context.Context, filter bson.M) ([]models.Task, error) {
	opts := options.Find().SetSort(bson.D{{Key: "topicId", Value: 1}, {Key: "order", Value: 1}, {Key: "_id", Value: 1}})
	cur, err := r.c.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var tasks []models.Task
	if err := cur.All(ctx, &tasks); err != nil {
		return nil, err
	}
	return tasks, nil
}
