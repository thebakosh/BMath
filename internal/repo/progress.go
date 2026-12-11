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

// Progress — статусы задач учеников, лог попыток и транзакции BCoin.
type Progress struct {
	status   *mongo.Collection
	attempts *mongo.Collection
	coins    *mongo.Collection
}

func NewProgress(d *mongo.Database) *Progress {
	return &Progress{
		status:   d.Collection(db.CollStatus),
		attempts: d.Collection(db.CollAttempts),
		coins:    d.Collection(db.CollCoins),
	}
}

func statusKey(userID, taskID bson.ObjectID) bson.M {
	return bson.M{"userId": userID, "taskId": taskID}
}

// MarkViewed отмечает задачу как открытую (skipped), если записи ещё нет.
// Решённую задачу не трогает.
func (r *Progress) MarkViewed(ctx context.Context, userID, taskID, topicID bson.ObjectID) error {
	_, err := r.status.UpdateOne(ctx, statusKey(userID, taskID), bson.M{"$setOnInsert": bson.M{
		"topicId":   topicID,
		"status":    models.StatusSkipped,
		"attempts":  0,
		"updatedAt": time.Now().UTC(),
	}}, options.UpdateOne().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) { // параллельный запрос уже создал запись
		return nil
	}
	return err
}

// RecordWrong увеличивает счётчик попыток. Статус решённой задачи не меняется.
func (r *Progress) RecordWrong(ctx context.Context, userID, taskID, topicID bson.ObjectID) error {
	update := bson.M{
		"$inc":         bson.M{"attempts": 1},
		"$set":         bson.M{"updatedAt": time.Now().UTC()},
		"$setOnInsert": bson.M{"topicId": topicID, "status": models.StatusSkipped},
	}
	_, err := r.status.UpdateOne(ctx, statusKey(userID, taskID), update, options.UpdateOne().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) { // гонка: запись появилась между поиском и вставкой
		_, err = r.status.UpdateOne(ctx, statusKey(userID, taskID), update)
	}
	return err
}

// RecordCorrect переводит задачу в solved. Возвращает true, только если именно этот
// вызов совершил переход (первое верное решение) — тогда и начисляется BCoin.
// Атомарность обеспечивают условие status != solved и уникальный индекс (userId, taskId).
func (r *Progress) RecordCorrect(ctx context.Context, userID, taskID, topicID bson.ObjectID, now time.Time) (bool, error) {
	filter := bson.M{"userId": userID, "taskId": taskID, "status": bson.M{"$ne": models.StatusSolved}}
	update := bson.M{
		"$inc":         bson.M{"attempts": 1},
		"$set":         bson.M{"status": models.StatusSolved, "firstSolvedAt": now, "updatedAt": now},
		"$setOnInsert": bson.M{"topicId": topicID},
	}
	res, err := r.status.UpdateOne(ctx, filter, update, options.UpdateOne().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		// Запись уже есть и она solved (иначе фильтр бы совпал) — либо её только что
		// создал параллельный запрос. Пробуем ещё раз без upsert.
		res, err = r.status.UpdateOne(ctx, filter, update)
	}
	if err != nil {
		return false, err
	}
	if res.ModifiedCount == 1 || res.UpsertedCount == 1 {
		return true, nil
	}
	// Уже решена раньше: просто считаем попытку.
	_, err = r.status.UpdateOne(ctx, statusKey(userID, taskID), bson.M{
		"$inc": bson.M{"attempts": 1},
		"$set": bson.M{"updatedAt": now},
	})
	return false, err
}

// ByUserTopic — статусы задач ученика в теме: taskId → статус.
func (r *Progress) ByUserTopic(ctx context.Context, userID, topicID bson.ObjectID) (map[bson.ObjectID]models.TaskStatus, error) {
	cur, err := r.status.Find(ctx, bson.M{"userId": userID, "topicId": topicID})
	if err != nil {
		return nil, err
	}
	var rows []models.TaskStatus
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[bson.ObjectID]models.TaskStatus, len(rows))
	for _, s := range rows {
		out[s.TaskID] = s
	}
	return out, nil
}

func (r *Progress) LogAttempt(ctx context.Context, a *models.Attempt) error {
	a.ID = bson.NewObjectID()
	_, err := r.attempts.InsertOne(ctx, a)
	return err
}

func (r *Progress) AddCoinTransaction(ctx context.Context, t *models.CoinTransaction) error {
	t.ID = bson.NewObjectID()
	_, err := r.coins.InsertOne(ctx, t)
	return err
}

// DeleteForTasks удаляет статусы и попытки удалённых задач (BCoin остаются у учеников).
func (r *Progress) DeleteForTasks(ctx context.Context, taskIDs []bson.ObjectID) error {
	if len(taskIDs) == 0 {
		return nil
	}
	filter := bson.M{"taskId": bson.M{"$in": taskIDs}}
	if _, err := r.status.DeleteMany(ctx, filter); err != nil {
		return err
	}
	_, err := r.attempts.DeleteMany(ctx, filter)
	return err
}

// TopicStat — сводка одного ученика по одной теме. Учитываются только
// опубликованные задачи: прогресс = решено / опубликовано (SPEC 6.5).
type TopicStat struct {
	UserID   bson.ObjectID `bson:"userId"`
	TopicID  bson.ObjectID `bson:"topicId"`
	Solved   int           `bson:"solved"`
	Started  int           `bson:"started"` // открытых задач: отложенные + решённые
	Attempts int           `bson:"attempts"`
	LastAt   *time.Time    `bson:"lastAt"`
}

// TopicStats агрегирует task_status по парам ученик–тема. match — фильтр по task_status
// (например {"userId": id} или {"userId": {"$in": ids}}).
func (r *Progress) TopicStats(ctx context.Context, match bson.M) ([]TopicStat, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: match}},
		// оставляем только статусы опубликованных задач
		{{Key: "$lookup", Value: bson.M{
			"from":         db.CollTasks,
			"localField":   "taskId",
			"foreignField": "_id",
			"pipeline": bson.A{
				bson.M{"$match": bson.M{"published": true}},
				bson.M{"$project": bson.M{"_id": 1}},
			},
			"as": "task",
		}}},
		{{Key: "$match", Value: bson.M{"task.0": bson.M{"$exists": true}}}},
		{{Key: "$group", Value: bson.M{
			"_id":      bson.M{"u": "$userId", "t": "$topicId"},
			"solved":   bson.M{"$sum": bson.M{"$cond": bson.A{bson.M{"$eq": bson.A{"$status", models.StatusSolved}}, 1, 0}}},
			"started":  bson.M{"$sum": 1},
			"attempts": bson.M{"$sum": "$attempts"},
			"lastAt":   bson.M{"$max": "$updatedAt"},
		}}},
		{{Key: "$project", Value: bson.M{
			"_id": 0, "userId": "$_id.u", "topicId": "$_id.t",
			"solved": 1, "started": 1, "attempts": 1, "lastAt": 1,
		}}},
	}
	cur, err := r.status.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var rows []TopicStat
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// Recent — последние изменённые статусы ученика (новые сверху).
// status — фильтр по статусу ("" — любые).
func (r *Progress) Recent(ctx context.Context, userID bson.ObjectID, status string, limit int64) ([]models.TaskStatus, error) {
	filter := bson.M{"userId": userID}
	if status != "" {
		filter["status"] = status
	}
	opts := options.Find().SetSort(bson.D{{Key: "updatedAt", Value: -1}}).SetLimit(limit)
	cur, err := r.status.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var rows []models.TaskStatus
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// AttemptsByUser — последние попытки ученика (новые сверху).
func (r *Progress) AttemptsByUser(ctx context.Context, userID bson.ObjectID, limit int64) ([]models.Attempt, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(limit)
	cur, err := r.attempts.Find(ctx, bson.M{"userId": userID}, opts)
	if err != nil {
		return nil, err
	}
	var rows []models.Attempt
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// CoinHistory — последние движения BCoin ученика (новые сверху).
func (r *Progress) CoinHistory(ctx context.Context, userID bson.ObjectID, limit int64) ([]models.CoinTransaction, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(limit)
	cur, err := r.coins.Find(ctx, bson.M{"userId": userID}, opts)
	if err != nil {
		return nil, err
	}
	var rows []models.CoinTransaction
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// DeleteForUser удаляет статусы, попытки и историю BCoin ученика (при удалении ученика).
func (r *Progress) DeleteForUser(ctx context.Context, userID bson.ObjectID) error {
	filter := bson.M{"userId": userID}
	for _, c := range []*mongo.Collection{r.status, r.attempts, r.coins} {
		if _, err := c.DeleteMany(ctx, filter); err != nil {
			return err
		}
	}
	return nil
}

// CountSolvedSince — сколько задач решено впервые начиная с момента since.
func (r *Progress) CountSolvedSince(ctx context.Context, since time.Time) (int64, error) {
	return r.status.CountDocuments(ctx, bson.M{"firstSolvedAt": bson.M{"$gte": since}})
}

// CountAttemptsSince — сколько ответов отправлено начиная с момента since.
func (r *Progress) CountAttemptsSince(ctx context.Context, since time.Time) (int64, error) {
	return r.attempts.CountDocuments(ctx, bson.M{"createdAt": bson.M{"$gte": since}})
}

// SolvedPerDay — число впервые решённых задач по дням (ключ "2006-01-02") в часовом поясе tz.
func (r *Progress) SolvedPerDay(ctx context.Context, since time.Time, tz string) (map[string]int, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"firstSolvedAt": bson.M{"$gte": since}}}},
		{{Key: "$group", Value: bson.M{
			"_id": bson.M{"$dateToString": bson.M{"format": "%Y-%m-%d", "date": "$firstSolvedAt", "timezone": tz}},
			"n":   bson.M{"$sum": 1},
		}}},
	}
	cur, err := r.status.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Day string `bson:"_id"`
		N   int    `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.Day] = row.N
	}
	return out, nil
}
