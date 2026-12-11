//go:build integration

package repo

import (
	"context"
	"sync"
	"testing"
	"time"

	"bmath/internal/models"
)

// Серия: тот же день — без изменений, следующий — +1, пропуск — заново; рекорд сохраняется.
func TestAddSolveCoinStreak(t *testing.T) {
	ctx := context.Background()
	users := NewUsers(testDB(t))
	u := &models.User{FirstName: "Пётр", Login: "petr", Role: models.RoleStudent}
	if err := users.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	day := func(d int) (string, string) {
		base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		return base.AddDate(0, 0, d).Format(models.DayLayout), base.AddDate(0, 0, d-1).Format(models.DayLayout)
	}
	steps := []struct {
		day    int
		coins  int
		streak int
		up     bool
	}{
		{0, 1, 1, true},
		{0, 2, 1, false}, // вторая задача в тот же день
		{1, 3, 2, true},
		{2, 4, 3, true},
		{4, 5, 1, true}, // пропущен день 3
		{5, 6, 2, true},
	}
	for i, s := range steps {
		today, yesterday := day(s.day)
		r, err := users.AddSolveCoin(ctx, u.ID, time.Now(), today, yesterday)
		if err != nil {
			t.Fatal(err)
		}
		if r.Coins != s.coins || r.Streak != s.streak || r.StreakUp != s.up {
			t.Errorf("шаг %d: %+v, want coins %d streak %d up %v", i, r, s.coins, s.streak, s.up)
		}
	}
	got, _ := users.ByID(ctx, u.ID)
	if got.Streak != 2 || got.BestStreak != 3 || got.Coins != 6 {
		t.Errorf("в базе: streak %d best %d coins %d", got.Streak, got.BestStreak, got.Coins)
	}

	// одновременно решённые задачи в новый день: серия +1 ровно один раз, «продлена» — у одного запроса
	today, yesterday := day(6)
	var wg sync.WaitGroup
	ups := make(chan bool, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := users.AddSolveCoin(ctx, u.ID, time.Now(), today, yesterday)
			if err != nil {
				t.Error(err)
				return
			}
			ups <- r.StreakUp
		}()
	}
	wg.Wait()
	close(ups)
	n := 0
	for up := range ups {
		if up {
			n++
		}
	}
	got, _ = users.ByID(ctx, u.ID)
	if n != 1 || got.Streak != 3 || got.Coins != 16 || got.BestStreak != 3 {
		t.Errorf("параллельно: up %d раз, streak %d, coins %d, best %d", n, got.Streak, got.Coins, got.BestStreak)
	}
}
