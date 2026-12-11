//go:build integration

// Интеграционные тесты с настоящей MongoDB:
//
//	MONGO_URI=mongodb://localhost:27017 go test -tags integration ./internal/repo/
package repo

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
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
	name := "bmath_it_" + bson.NewObjectID().Hex()
	client, database, err := db.Connect(ctx, uri, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.EnsureIndexes(ctx, database); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = database.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return database
}

// Параллельные верные ответы на одну задачу: переход в solved — ровно один.
func TestRecordCorrectConcurrent(t *testing.T) {
	ctx := context.Background()
	p := NewProgress(testDB(t))
	user, task, topic := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()

	for _, viewedFirst := range []bool{false, true} {
		task = bson.NewObjectID()
		if viewedFirst {
			if err := p.MarkViewed(ctx, user, task, topic); err != nil {
				t.Fatal(err)
			}
		}
		var firsts atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				first, err := p.RecordCorrect(ctx, user, task, topic, time.Now())
				if err != nil {
					t.Error(err)
				}
				if first {
					firsts.Add(1)
				}
			}()
		}
		wg.Wait()
		if n := firsts.Load(); n != 1 {
			t.Fatalf("viewedFirst=%v: первых решений %d, ожидалось 1", viewedFirst, n)
		}
		st, err := p.ByUserTopic(ctx, user, topic)
		if err != nil {
			t.Fatal(err)
		}
		rec := st[task]
		if rec.Status != models.StatusSolved || rec.Attempts != 20 || rec.FirstSolvedAt == nil {
			t.Fatalf("viewedFirst=%v: запись %+v", viewedFirst, rec)
		}
	}
}

// Неверный ответ после решения не сбрасывает статус; просмотр не трогает решённую.
func TestStatusTransitions(t *testing.T) {
	ctx := context.Background()
	p := NewProgress(testDB(t))
	user, task, topic := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	status := func() models.TaskStatus {
		st, err := p.ByUserTopic(ctx, user, topic)
		must(err)
		return st[task]
	}

	must(p.RecordWrong(ctx, user, task, topic))
	if s := status(); s.Status != models.StatusSkipped || s.Attempts != 1 {
		t.Fatalf("после неверного: %+v", s)
	}
	first, err := p.RecordCorrect(ctx, user, task, topic, time.Now())
	must(err)
	if !first {
		t.Fatal("первое верное решение не распознано")
	}
	must(p.RecordWrong(ctx, user, task, topic))
	must(p.MarkViewed(ctx, user, task, topic))
	again, err := p.RecordCorrect(ctx, user, task, topic, time.Now())
	must(err)
	if again {
		t.Fatal("повторное решение не должно считаться первым")
	}
	if s := status(); s.Status != models.StatusSolved || s.Attempts != 4 {
		t.Fatalf("итог: %+v", s)
	}

	must(p.DeleteForTasks(ctx, []bson.ObjectID{task}))
	if s := status(); s.Status != "" {
		t.Fatalf("статус не удалён: %+v", s)
	}
}

// TopicStats считает только опубликованные задачи и группирует по ученику и теме.
func TestTopicStats(t *testing.T) {
	ctx := context.Background()
	d := testDB(t)
	p, tasks := NewProgress(d), NewTasks(d)
	user, other, topic := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()

	var ids []bson.ObjectID
	for i, published := range []bool{true, true, true, false} {
		task := &models.Task{TopicID: topic, Order: i + 1, Statement: "x", AnswerType: "number", Answers: []string{"1"}, Published: published}
		if err := tasks.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.ID)
	}
	now := time.Now()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := p.RecordCorrect(ctx, user, ids[0], topic, now)
	must(err)
	must(p.RecordWrong(ctx, user, ids[1], topic))
	must(p.RecordWrong(ctx, user, ids[1], topic))
	_, err = p.RecordCorrect(ctx, user, ids[3], topic, now) // черновик — не считается
	must(err)
	must(p.MarkViewed(ctx, other, ids[2], topic))

	rows, err := p.TopicStats(ctx, bson.M{"userId": bson.M{"$in": []bson.ObjectID{user, other}}})
	must(err)
	got := map[bson.ObjectID]TopicStat{}
	for _, r := range rows {
		got[r.UserID] = r
	}
	if s := got[user]; s.Solved != 1 || s.Started != 2 || s.Attempts != 3 || s.LastAt == nil {
		t.Errorf("ученик: %+v", s)
	}
	if s := got[other]; s.Solved != 0 || s.Started != 1 {
		t.Errorf("второй: %+v", s)
	}

	skipped, err := p.Recent(ctx, user, models.StatusSkipped, 10)
	must(err)
	if len(skipped) != 1 || skipped[0].TaskID != ids[1] {
		t.Errorf("отложенные: %+v", skipped)
	}
}

// Рейтинг: BCoin по убыванию, при равенстве — кто раньше набрал; заблокированные не видны.
func TestRankingAndCoins(t *testing.T) {
	ctx := context.Background()
	users := NewUsers(testDB(t))
	group := bson.NewObjectID()
	t0 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	mk := func(login string, coins int, at *time.Time, blocked bool) bson.ObjectID {
		u := &models.User{FirstName: login, LastName: "Т", Login: login, Role: models.RoleStudent,
			GroupID: &group, Coins: coins, LastSolvedAt: at, Blocked: blocked}
		if err := users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	late, early := t0.Add(time.Hour), t0
	a := mk("a", 5, &late, false)
	b := mk("b", 5, &early, false)
	c := mk("c", 7, &late, false)
	mk("d", 100, &early, true)
	mk("e", 0, nil, false)

	list, err := users.Ranking(ctx, &group)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, u := range list {
		order = append(order, u.FirstName)
	}
	if got := strings.Join(order, ","); got != "c,b,a,e" {
		t.Fatalf("порядок %s, ожидалось c,b,a,e", got)
	}

	if _, err := users.AddCoins(ctx, a, -6, time.Now()); !errors.Is(err, ErrNotEnoughCoins) {
		t.Fatalf("списание больше баланса: %v", err)
	}
	if n, err := users.AddCoins(ctx, a, -2, time.Now()); err != nil || n != 3 {
		t.Fatalf("списание: %d %v", n, err)
	}
	if before, err := users.ResetCoins(ctx, c); err != nil || before != 7 {
		t.Fatalf("сброс: %d %v", before, err)
	}
	if before, err := users.ResetCoins(ctx, c); err != nil || before != 0 {
		t.Fatalf("повторный сброс: %d %v", before, err)
	}
	_ = b
}
