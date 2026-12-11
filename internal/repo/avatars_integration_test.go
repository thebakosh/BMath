//go:build integration

package repo

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"bmath/internal/models"
)

// Аватар и никнейм: сохранение, попадание в лидерборд, удаление вместе с учеником.
func TestAvatarAndNickname(t *testing.T) {
	ctx := context.Background()
	users := NewUsers(testDB(t))
	u := &models.User{FirstName: "Пётр", LastName: "Иванов", Login: "petr.i", Role: models.RoleStudent}
	if err := users.Create(ctx, u); err != nil {
		t.Fatal(err)
	}

	if _, err := users.Avatar(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("аватара ещё нет, err = %v", err)
	}
	ver, err := users.PutAvatar(ctx, u.ID, []byte("jpeg-1"))
	if err != nil || ver == 0 {
		t.Fatalf("PutAvatar: %d, %v", ver, err)
	}
	if err := users.SetNickname(ctx, u.ID, "Матрица"); err != nil {
		t.Fatal(err)
	}
	a, err := users.Avatar(ctx, u.ID)
	if err != nil || !bytes.Equal(a.Data, []byte("jpeg-1")) {
		t.Fatalf("Avatar: %v, %v", a, err)
	}

	rank, err := users.Ranking(ctx, nil)
	if err != nil || len(rank) != 1 {
		t.Fatalf("Ranking: %v, %v", rank, err)
	}
	if rank[0].Nickname != "Матрица" || rank[0].AvatarVersion != ver {
		t.Errorf("в лидерборде нет ника/аватара: %+v", rank[0])
	}

	if err := users.SetNickname(ctx, u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := users.DeleteAvatar(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := users.ByID(ctx, u.ID)
	if got.Nickname != "" || got.AvatarVersion != 0 {
		t.Errorf("после удаления: %+v", got)
	}
	if _, err := users.Avatar(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("картинка не удалена: %v", err)
	}

	// удаление ученика убирает и картинку
	if _, err := users.PutAvatar(ctx, u.ID, []byte("jpeg-2")); err != nil {
		t.Fatal(err)
	}
	if err := users.Delete(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Avatar(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("картинка осталась после удаления ученика: %v", err)
	}
	if _, err := users.PutAvatar(ctx, u.ID, []byte("x")); !errors.Is(err, ErrNotFound) {
		t.Errorf("аватар для несуществующего ученика: %v", err)
	}
}
