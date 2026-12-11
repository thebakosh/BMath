package repo

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"bmath/internal/db"
	"bmath/internal/models"
)

type Users struct {
	c       *mongo.Collection
	avatars *mongo.Collection
}

func NewUsers(d *mongo.Database) *Users {
	return &Users{c: d.Collection(db.CollUsers), avatars: d.Collection(db.CollAvatars)}
}

func (r *Users) Create(ctx context.Context, u *models.User) error {
	now := time.Now().UTC()
	if u.ID.IsZero() {
		u.ID = bson.NewObjectID()
	}
	u.CreatedAt, u.UpdatedAt = now, now
	_, err := r.c.InsertOne(ctx, u)
	return wrap(err)
}

func (r *Users) ByID(ctx context.Context, id bson.ObjectID) (*models.User, error) {
	return r.findOne(ctx, bson.M{"_id": id})
}

func (r *Users) ByLogin(ctx context.Context, login string) (*models.User, error) {
	return r.findOne(ctx, bson.M{"login": login})
}

func (r *Users) findOne(ctx context.Context, filter bson.M) (*models.User, error) {
	var u models.User
	if err := r.c.FindOne(ctx, filter).Decode(&u); err != nil {
		return nil, wrap(err)
	}
	return &u, nil
}

func (r *Users) LoginExists(ctx context.Context, login string) (bool, error) {
	n, err := r.c.CountDocuments(ctx, bson.M{"login": login}, options.Count().SetLimit(1))
	return n > 0, err
}

// ListStudents возвращает учеников, отсортированных по фамилии и имени.
// Если groupID не nil — только учеников этой группы.
func (r *Users) ListStudents(ctx context.Context, groupID *bson.ObjectID) ([]models.User, error) {
	filter := bson.M{"role": models.RoleStudent}
	if groupID != nil {
		filter["groupId"] = *groupID
	}
	return r.find(ctx, filter)
}

func (r *Users) ByIDs(ctx context.Context, ids []bson.ObjectID) ([]models.User, error) {
	return r.find(ctx, bson.M{"_id": bson.M{"$in": ids}})
}

func (r *Users) find(ctx context.Context, filter bson.M) ([]models.User, error) {
	opts := options.Find().SetSort(bson.D{{Key: "lastName", Value: 1}, {Key: "firstName", Value: 1}})
	cur, err := r.c.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var users []models.User
	if err := cur.All(ctx, &users); err != nil {
		return nil, err
	}
	return users, nil
}

func (r *Users) CountStudents(ctx context.Context) (int64, error) {
	return r.c.CountDocuments(ctx, bson.M{"role": models.RoleStudent})
}

func (r *Users) CountInGroup(ctx context.Context, groupID bson.ObjectID) (int64, error) {
	return r.c.CountDocuments(ctx, bson.M{"groupId": groupID})
}

// CountByGroup — количество учеников в каждой группе.
func (r *Users) CountByGroup(ctx context.Context) (map[bson.ObjectID]int, error) {
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"role": models.RoleStudent, "groupId": bson.M{"$ne": nil}}}},
		{{Key: "$group", Value: bson.M{"_id": "$groupId", "n": bson.M{"$sum": 1}}}},
	}
	cur, err := r.c.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID bson.ObjectID `bson:"_id"`
		N  int           `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[bson.ObjectID]int, len(rows))
	for _, row := range rows {
		out[row.ID] = row.N
	}
	return out, nil
}

func (r *Users) SetPassword(ctx context.Context, id bson.ObjectID, hash string, mustChange bool) error {
	return r.update(ctx, id, bson.M{"passwordHash": hash, "mustChangePassword": mustChange})
}

func (r *Users) SetMustChangePassword(ctx context.Context, id bson.ObjectID, v bool) error {
	return r.update(ctx, id, bson.M{"mustChangePassword": v})
}

// SolveResult — баланс и серия после начисления за решённую задачу.
type SolveResult struct {
	Coins    int
	Streak   int
	StreakUp bool // первая решённая задача за сегодня: серия продлена или началась
}

// AddSolveCoin начисляет +1 BCoin за решённую задачу и продлевает серию.
// today/yesterday — дни в часовом поясе школы (models.DayLayout).
// Всё одним атомарным обновлением: две задачи, решённые одновременно, не собьют счёт.
// lastSolvedAt нужен для тай-брейка в лидерборде.
func (r *Users) AddSolveCoin(ctx context.Context, id bson.ObjectID, at time.Time, today, yesterday string) (SolveResult, error) {
	update := mongo.Pipeline{
		{{Key: "$set", Value: bson.D{
			{Key: "coins", Value: bson.D{{Key: "$add", Value: bson.A{"$coins", 1}}}},
			{Key: "lastSolvedAt", Value: at},
			{Key: "streak", Value: bson.D{{Key: "$switch", Value: bson.D{
				{Key: "branches", Value: bson.A{
					bson.D{{Key: "case", Value: bson.D{{Key: "$eq", Value: bson.A{"$streakDay", today}}}},
						{Key: "then", Value: bson.D{{Key: "$max", Value: bson.A{"$streak", 1}}}}},
					bson.D{{Key: "case", Value: bson.D{{Key: "$eq", Value: bson.A{"$streakDay", yesterday}}}},
						{Key: "then", Value: bson.D{{Key: "$add", Value: bson.A{bson.D{{Key: "$ifNull", Value: bson.A{"$streak", 0}}}, 1}}}}},
				}},
				{Key: "default", Value: 1},
			}}}},
		}}},
		{{Key: "$set", Value: bson.D{
			{Key: "bestStreak", Value: bson.D{{Key: "$max", Value: bson.A{"$bestStreak", "$streak"}}}},
			{Key: "streakDay", Value: today},
		}}},
	}
	// документ ДО обновления: по нему однозначно видно, продлилась ли серия именно этим решением
	var before models.User
	err := r.c.FindOneAndUpdate(ctx, bson.M{"_id": id}, update,
		options.FindOneAndUpdate().SetReturnDocument(options.Before).
			SetProjection(bson.M{"coins": 1, "streak": 1, "streakDay": 1}),
	).Decode(&before)
	if err != nil {
		return SolveResult{}, wrap(err)
	}
	return SolveResult{
		Coins:    before.Coins + 1,
		Streak:   models.NextStreak(before.StreakDay, before.Streak, today, yesterday),
		StreakUp: before.StreakDay != today,
	}, nil
}

func (r *Users) TouchActive(ctx context.Context, id bson.ObjectID, at time.Time) error {
	_, err := r.c.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"lastActiveAt": at}})
	return err
}

func (r *Users) update(ctx context.Context, id bson.ObjectID, set bson.M) error {
	set["updatedAt"] = time.Now().UTC()
	res, err := r.c.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
	if err != nil {
		return wrap(err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// ErrNotEnoughCoins — списание увело бы баланс в минус.
var ErrNotEnoughCoins = errors.New("недостаточно BCoin")

// Ranking — незаблокированные ученики в порядке лидерборда (SPEC 6.3): по BCoin по убыванию,
// при равенстве выше тот, кто раньше набрал это количество (lastSolvedAt по возрастанию).
// groupID != nil — только эта группа.
func (r *Users) Ranking(ctx context.Context, groupID *bson.ObjectID) ([]models.User, error) {
	filter := bson.M{"role": models.RoleStudent, "blocked": bson.M{"$ne": true}}
	if groupID != nil {
		filter["groupId"] = *groupID
	}
	opts := options.Find().
		SetSort(bson.D{
			{Key: "coins", Value: -1}, {Key: "lastSolvedAt", Value: 1},
			{Key: "lastName", Value: 1}, {Key: "firstName", Value: 1}, {Key: "_id", Value: 1},
		}).
		SetProjection(bson.M{
			"firstName": 1, "lastName": 1, "nickname": 1, "avatarVersion": 1,
			"groupId": 1, "coins": 1, "lastSolvedAt": 1, "role": 1, "streak": 1, "streakDay": 1,
		}).
		SetCollation(&options.Collation{Locale: "ru"})
	cur, err := r.c.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	var users []models.User
	if err := cur.All(ctx, &users); err != nil {
		return nil, err
	}
	return users, nil
}

// UpdateProfile меняет имя, фамилию, логин и группу ученика.
func (r *Users) UpdateProfile(ctx context.Context, id bson.ObjectID, firstName, lastName, login string, groupID bson.ObjectID) error {
	return r.update(ctx, id, bson.M{"firstName": firstName, "lastName": lastName, "login": login, "groupId": groupID})
}

func (r *Users) SetBlocked(ctx context.Context, id bson.ObjectID, blocked bool) error {
	return r.update(ctx, id, bson.M{"blocked": blocked})
}

func (r *Users) Delete(ctx context.Context, id bson.ObjectID) error {
	if _, err := r.avatars.DeleteOne(ctx, bson.M{"_id": id}); err != nil {
		return err
	}
	res, err := r.c.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// AddCoins меняет баланс на delta (ручная корректировка учителем) и возвращает новый баланс.
// Баланс не может стать отрицательным. lastSolvedAt обновляется: для тай-брейка
// важно, когда ученик пришёл к текущему количеству BCoin.
func (r *Users) AddCoins(ctx context.Context, id bson.ObjectID, delta int, at time.Time) (int, error) {
	filter := bson.M{"_id": id}
	if delta < 0 {
		filter["coins"] = bson.M{"$gte": -delta}
	}
	var u models.User
	err := r.c.FindOneAndUpdate(ctx, filter,
		bson.M{"$inc": bson.M{"coins": delta}, "$set": bson.M{"lastSolvedAt": at, "updatedAt": at}},
		options.FindOneAndUpdate().SetReturnDocument(options.After).SetProjection(bson.M{"coins": 1}),
	).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) && delta < 0 {
		if _, err := r.ByID(ctx, id); err != nil {
			return 0, err
		}
		return 0, ErrNotEnoughCoins
	}
	if err != nil {
		return 0, wrap(err)
	}
	return u.Coins, nil
}

// ResetCoins обнуляет баланс (сброс рейтинга) и возвращает баланс до сброса.
func (r *Users) ResetCoins(ctx context.Context, id bson.ObjectID) (int, error) {
	var u models.User
	err := r.c.FindOneAndUpdate(ctx, bson.M{"_id": id, "coins": bson.M{"$ne": 0}},
		bson.M{"$set": bson.M{"coins": 0, "updatedAt": time.Now().UTC()}, "$unset": bson.M{"lastSolvedAt": ""}},
		options.FindOneAndUpdate().SetProjection(bson.M{"coins": 1}),
	).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil // уже 0
	}
	if err != nil {
		return 0, err
	}
	return u.Coins, nil
}

// CountActiveSince — сколько учеников заходили начиная с момента since.
func (r *Users) CountActiveSince(ctx context.Context, since time.Time) (int64, error) {
	return r.c.CountDocuments(ctx, bson.M{"role": models.RoleStudent, "lastActiveAt": bson.M{"$gte": since}})
}

// SetNickname меняет никнейм; пустая строка — убрать никнейм.
func (r *Users) SetNickname(ctx context.Context, id bson.ObjectID, nick string) error {
	if nick == "" {
		return r.unset(ctx, id, "nickname")
	}
	return r.update(ctx, id, bson.M{"nickname": nick})
}

func (r *Users) unset(ctx context.Context, id bson.ObjectID, field string) error {
	res, err := r.c.UpdateOne(ctx, bson.M{"_id": id},
		bson.M{"$unset": bson.M{field: ""}, "$set": bson.M{"updatedAt": time.Now().UTC()}})
	if err != nil {
		return wrap(err)
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// PutAvatar сохраняет картинку и возвращает новую версию аватара (она попадает в ссылку).
func (r *Users) PutAvatar(ctx context.Context, id bson.ObjectID, data []byte) (int64, error) {
	if _, err := r.ByID(ctx, id); err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	_, err := r.avatars.ReplaceOne(ctx, bson.M{"_id": id},
		models.Avatar{UserID: id, Data: data, UpdatedAt: now}, options.Replace().SetUpsert(true))
	if err != nil {
		return 0, err
	}
	version := now.UnixMilli()
	return version, r.update(ctx, id, bson.M{"avatarVersion": version})
}

// Avatar возвращает картинку аватара. ErrNotFound — аватара нет.
func (r *Users) Avatar(ctx context.Context, id bson.ObjectID) (*models.Avatar, error) {
	var a models.Avatar
	if err := r.avatars.FindOne(ctx, bson.M{"_id": id}).Decode(&a); err != nil {
		return nil, wrap(err)
	}
	return &a, nil
}

// DeleteAvatar убирает аватар (картинку и ссылку на неё у пользователя).
func (r *Users) DeleteAvatar(ctx context.Context, id bson.ObjectID) error {
	if err := r.unset(ctx, id, "avatarVersion"); err != nil {
		return err
	}
	_, err := r.avatars.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
