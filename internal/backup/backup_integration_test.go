//go:build integration

package backup

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"bmath/internal/db"
	"bmath/internal/models"
)

func testDB(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("MONGO_URI")
	if uri == "" {
		t.Skip("MONGO_URI не задан")
	}
	ctx := context.Background()
	client, database, err := db.Connect(ctx, uri, "bmath_it_"+bson.NewObjectID().Hex())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = database.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return database
}

// Экспорт → восстановление в пустую базу даёт те же документы с теми же типами.
func TestExportRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	src, dst := testDB(t), testDB(t)
	at := time.Date(2026, 3, 1, 12, 30, 0, 0, time.UTC)
	gid := bson.NewObjectID()
	user := models.User{ID: bson.NewObjectID(), FirstName: "Аружан", Login: "aruzhan.k", Role: models.RoleStudent,
		GroupID: &gid, Coins: 3, LastSolvedAt: &at, CreatedAt: at}
	if _, err := src.Collection(db.CollUsers).InsertOne(ctx, user); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Collection(db.CollGroups).InsertOne(ctx, models.Group{ID: gid, Name: "6А", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := Export(ctx, src, &buf); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	counts, err := Restore(ctx, dst, bytes.NewReader(data), false)
	if err != nil {
		t.Fatalf("восстановление: %v\n%s", err, data)
	}
	if counts[db.CollUsers] != 1 || counts[db.CollGroups] != 1 {
		t.Fatalf("counts: %v", counts)
	}
	var got models.User
	if err := dst.Collection(db.CollUsers).FindOne(ctx, bson.M{"_id": user.ID}).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Login != user.Login || got.Coins != 3 || got.GroupID == nil || *got.GroupID != gid || !got.LastSolvedAt.Equal(at) {
		t.Fatalf("после восстановления: %+v", got)
	}

	// второй раз в непустую базу — отказ, с replace — можно
	if _, err := Restore(ctx, dst, bytes.NewReader(data), false); err == nil {
		t.Fatal("восстановление в непустую базу должно отклоняться")
	}
	if _, err := Restore(ctx, dst, bytes.NewReader(data), true); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if n, _ := dst.Collection(db.CollUsers).CountDocuments(ctx, bson.M{}); n != 1 {
		t.Fatalf("после replace пользователей %d", n)
	}
	if _, err := Restore(ctx, dst, bytes.NewReader([]byte(`{"app":"other"}`)), true); err == nil {
		t.Fatal("чужой файл должен отклоняться")
	}
}
