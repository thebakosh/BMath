//go:build integration

package backup

import (
	"bytes"
	"context"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/config"
	"bmath/internal/db"
	"bmath/internal/models"
)

// Автобэкап: «пора?» по времени, хранятся последние keep, сохранённый .json.gz восстанавливается целиком.
func TestAutoBackup(t *testing.T) {
	ctx := context.Background()
	src, dst := testDB(t), testDB(t)
	if err := db.EnsureIndexes(ctx, src); err != nil {
		t.Fatal(err)
	}
	user := models.User{ID: bson.NewObjectID(), FirstName: "Аружан", Login: "aruzhan.k", Role: models.RoleStudent,
		Nickname: "Звезда", AvatarVersion: 1, Streak: 4, BestStreak: 7, StreakDay: "2026-12-09"}
	if _, err := src.Collection(db.CollUsers).InsertOne(ctx, user); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Collection(db.CollAvatars).InsertOne(ctx, models.Avatar{UserID: user.ID, Data: []byte{0xFF, 0xD8, 1, 2}}); err != nil {
		t.Fatal(err)
	}

	clock := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	a := NewAuto(src, &config.Config{BackupKeep: 3}, time.UTC)
	a.now = func() time.Time { return clock }

	if due, err := a.Due(ctx); err != nil || !due {
		t.Fatalf("пустая история — пора делать бэкап: %v %v", due, err)
	}
	for i := 0; i < 5; i++ {
		st, err := a.Make(ctx, KindAuto)
		if err != nil {
			t.Fatal(err)
		}
		if !st.InDB || st.Size == 0 || st.Emailed || st.EmailError != "" {
			t.Fatalf("бэкап %d: %+v", i, st)
		}
		if due, _ := a.Due(ctx); due {
			t.Fatal("сразу после бэкапа — ещё не пора")
		}
		clock = clock.Add(23 * time.Hour)
		if due, _ := a.Due(ctx); due {
			t.Fatal("через 23 часа — ещё рано")
		}
		clock = clock.Add(time.Hour)
		if due, _ := a.Due(ctx); !due {
			t.Fatal("через сутки — пора")
		}
	}

	list, err := a.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("хранится %d, нужно 3", len(list))
	}
	if len(list[0].Data) != 0 {
		t.Error("List не должен тянуть содержимое")
	}
	if !list[0].CreatedAt.After(list[2].CreatedAt) {
		t.Error("новые должны быть сверху")
	}
	if n, _ := src.Collection(db.CollBackups).CountDocuments(ctx, bson.M{}); n != 3 {
		t.Errorf("в коллекции %d", n)
	}

	st, err := a.Get(ctx, list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Data[0] != 0x1f || st.Data[1] != 0x8b {
		t.Fatal("ожидался gzip")
	}
	counts, err := Restore(ctx, dst, bytesReader(st.Data), false)
	if err != nil {
		t.Fatal(err)
	}
	if counts[db.CollUsers] != 1 || counts[db.CollAvatars] != 1 {
		t.Errorf("восстановлено: %v", counts)
	}
	if _, ok := counts[db.CollBackups]; ok {
		t.Error("бэкапы не должны попадать в бэкап")
	}
	var got models.User
	if err := dst.Collection(db.CollUsers).FindOne(ctx, bson.M{"_id": user.ID}).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Nickname != "Звезда" || got.BestStreak != 7 || got.StreakDay != "2026-12-09" {
		t.Errorf("после восстановления: %+v", got)
	}
}

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }
