// Package db отвечает за подключение к MongoDB и создание индексов.
package db

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Названия коллекций.
const (
	CollUsers    = "users"
	CollGroups   = "groups"
	CollSessions = "sessions"
	CollTopics   = "topics"
	CollTasks    = "tasks"
	CollStatus   = "task_status"
	CollAttempts = "attempts"
	CollCoins    = "coin_transactions"
	CollAvatars  = "avatars"
	CollBackups  = "backups" // автобэкапы (сами в бэкап не входят)
)

// Connect подключается к MongoDB и ждёт, пока база ответит на ping.
// Несколько попыток нужны, чтобы пережить медленный старт контейнера или Atlas.
func Connect(ctx context.Context, uri, dbName string) (*mongo.Client, *mongo.Database, error) {
	client, err := mongo.Connect(options.Client().
		ApplyURI(uri).
		SetServerSelectionTimeout(5 * time.Second).
		SetAppName("bmath"))
	if err != nil {
		return nil, nil, fmt.Errorf("mongo connect: %w", err)
	}

	const attempts = 6
	for i := 1; ; i++ {
		err = Ping(ctx, client)
		if err == nil {
			break
		}
		if i == attempts {
			_ = client.Disconnect(context.Background())
			return nil, nil, fmt.Errorf("mongo ping: %w", err)
		}
		slog.Warn("MongoDB недоступна, повтор", "attempt", i, "err", err)
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return client, client.Database(dbName), nil
}

// Ping проверяет доступность базы (используется и в /health).
func Ping(ctx context.Context, client *mongo.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return client.Ping(ctx, nil)
}

// EnsureIndexes создаёт индексы. Операция идемпотентна — безопасно вызывать при каждом старте.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	indexes := map[string][]mongo.IndexModel{
		CollUsers: {
			{Keys: bson.D{{Key: "login", Value: 1}}, Options: options.Index().SetUnique(true)},
			// для лидерборда
			{Keys: bson.D{{Key: "groupId", Value: 1}, {Key: "coins", Value: -1}, {Key: "lastSolvedAt", Value: 1}}},
		},
		CollGroups: {
			{Keys: bson.D{{Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)},
		},
		CollSessions: {
			// TTL: Mongo сама удаляет истёкшие сессии
			{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)},
			{Keys: bson.D{{Key: "userId", Value: 1}}},
		},
		CollTopics: {
			{Keys: bson.D{{Key: "grade", Value: 1}, {Key: "order", Value: 1}}},
		},
		CollTasks: {
			{Keys: bson.D{{Key: "topicId", Value: 1}, {Key: "order", Value: 1}}},
		},
		CollStatus: {
			// гарантирует одну запись на пару ученик–задача → BCoin начисляется один раз
			{Keys: bson.D{{Key: "userId", Value: 1}, {Key: "taskId", Value: 1}}, Options: options.Index().SetUnique(true)},
			{Keys: bson.D{{Key: "userId", Value: 1}, {Key: "topicId", Value: 1}}},
			{Keys: bson.D{{Key: "userId", Value: 1}, {Key: "updatedAt", Value: -1}}},
			{Keys: bson.D{{Key: "firstSolvedAt", Value: 1}}},
			{Keys: bson.D{{Key: "taskId", Value: 1}}},
		},
		CollAttempts: {
			{Keys: bson.D{{Key: "userId", Value: 1}, {Key: "taskId", Value: 1}, {Key: "createdAt", Value: -1}}},
			{Keys: bson.D{{Key: "userId", Value: 1}, {Key: "createdAt", Value: -1}}},
			{Keys: bson.D{{Key: "createdAt", Value: 1}}},
			{Keys: bson.D{{Key: "taskId", Value: 1}}},
		},
		CollCoins: {
			{Keys: bson.D{{Key: "userId", Value: 1}, {Key: "createdAt", Value: -1}}},
		},
		CollBackups: {
			{Keys: bson.D{{Key: "createdAt", Value: -1}}},
		},
	}
	for coll, models := range indexes {
		if _, err := db.Collection(coll).Indexes().CreateMany(ctx, models); err != nil {
			return fmt.Errorf("индексы %s: %w", coll, err)
		}
	}
	return nil
}
