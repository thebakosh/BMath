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

type Users struct {
	c *mongo.Collection
}

func NewUsers(d *mongo.Database) *Users {
	return &Users{c: d.Collection(db.CollUsers)}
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
