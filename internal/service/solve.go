package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/answer"
	"bmath/internal/models"
	"bmath/internal/repo"
)

// Минимальный интервал между проверками ответа на одну задачу (защита от перебора).
const AnswerInterval = 2 * time.Second

const maxInputLen = 100

type Solve struct {
	topics   *repo.Topics
	tasks    *repo.Tasks
	progress *repo.Progress
	users    *repo.Users
	throttle *Throttle
	loc      *time.Location // часовой пояс школы: «день» для серии
}

func NewSolve(topics *repo.Topics, tasks *repo.Tasks, progress *repo.Progress, users *repo.Users, loc *time.Location) *Solve {
	return &Solve{topics: topics, tasks: tasks, progress: progress, users: users, throttle: NewThrottle(AnswerInterval), loc: loc}
}

// TaskItem — задача в ряду кружков: номер в теме (с 1) и статус ученика.
type TaskItem struct {
	N      int
	Task   models.Task
	Status string
}

type TopicView struct {
	Topic   *models.Topic
	Items   []TaskItem
	Current *TaskItem
	Solved  int
	Total   int
	Prev    int // 0 — нет
	Next    int // 0 — нет
	Preview bool
}

func (v *TopicView) Percent() int {
	if v.Total == 0 {
		return 0
	}
	return v.Solved * 100 / v.Total
}

// loadTopic возвращает тему и её задачи. Ученик видит только опубликованное;
// учитель (preview) — всё, включая черновики.
func (s *Solve) loadTopic(ctx context.Context, u *models.User, topicID bson.ObjectID) (*models.Topic, []models.Task, error) {
	topic, err := s.topics.ByID(ctx, topicID)
	if err != nil {
		return nil, nil, err
	}
	preview := u.IsAdmin()
	if !topic.Published && !preview {
		return nil, nil, repo.ErrNotFound
	}
	tasks, err := s.tasks.ListByTopic(ctx, topicID, !preview)
	if err != nil {
		return nil, nil, err
	}
	return topic, tasks, nil
}

// buildView собирает ряд задач со статусами ученика.
func (s *Solve) buildView(ctx context.Context, u *models.User, topic *models.Topic, tasks []models.Task) (*TopicView, error) {
	v := &TopicView{Topic: topic, Total: len(tasks), Preview: u.IsAdmin()}
	statuses := map[bson.ObjectID]models.TaskStatus{}
	if !v.Preview {
		var err error
		if statuses, err = s.progress.ByUserTopic(ctx, u.ID, topic.ID); err != nil {
			return nil, err
		}
	}
	v.Items = make([]TaskItem, len(tasks))
	for i, t := range tasks {
		st := models.StatusNew
		if rec, ok := statuses[t.ID]; ok {
			st = rec.Status
		}
		if st == models.StatusSolved {
			v.Solved++
		}
		v.Items[i] = TaskItem{N: i + 1, Task: t, Status: st}
	}
	return v, nil
}

// FirstUnsolved — номер первой нерешённой задачи темы (1, если решены все).
func (s *Solve) FirstUnsolved(ctx context.Context, u *models.User, topicID bson.ObjectID) (int, error) {
	topic, tasks, err := s.loadTopic(ctx, u, topicID)
	if err != nil {
		return 0, err
	}
	if len(tasks) == 0 {
		return 0, repo.ErrNotFound
	}
	v, err := s.buildView(ctx, u, topic, tasks)
	if err != nil {
		return 0, err
	}
	for _, it := range v.Items {
		if it.Status != models.StatusSolved {
			return it.N, nil
		}
	}
	return 1, nil
}

// OpenTask — страница задачи №n. Ученику задача сразу отмечается как открытая (skipped).
func (s *Solve) OpenTask(ctx context.Context, u *models.User, topicID bson.ObjectID, n int) (*TopicView, error) {
	topic, tasks, err := s.loadTopic(ctx, u, topicID)
	if err != nil {
		return nil, err
	}
	if n < 1 || n > len(tasks) {
		return nil, repo.ErrNotFound
	}
	if !u.IsAdmin() {
		if err := s.progress.MarkViewed(ctx, u.ID, tasks[n-1].ID, topic.ID); err != nil {
			return nil, err
		}
	}
	v, err := s.buildView(ctx, u, topic, tasks)
	if err != nil {
		return nil, err
	}
	v.Current = &v.Items[n-1]
	if n > 1 {
		v.Prev = n - 1
	}
	if n < len(tasks) {
		v.Next = n + 1
	}
	return v, nil
}

// AnswerResult — итог проверки ответа.
type AnswerResult struct {
	Empty      bool // пустой ответ — ничего не записано
	TooFast    bool // слишком частые попытки — ничего не записано
	NotNumber  bool // в числовой задаче введено не число — ничего не записано
	Correct    bool
	FirstSolve bool // первое верное решение: +1 BCoin
	Preview    bool // режим учителя: ничего не записано
	Coins      int  // баланс после ответа
	Streak     int  // серия после ответа (если FirstSolve)
	StreakUp   bool // первая решённая задача за сегодня — серия продлена/началась
	View       *TopicView
	Item       *TaskItem // задача, на которую отвечали (с обновлённым статусом)
}

// Submit проверяет ответ. Проверка только на сервере, правильный ответ клиенту не отдаётся.
func (s *Solve) Submit(ctx context.Context, u *models.User, taskID bson.ObjectID, input string) (*AnswerResult, error) {
	res := &AnswerResult{Preview: u.IsAdmin(), Coins: u.Coins}
	input = strings.TrimSpace(input)
	if utf8.RuneCountInString(input) > maxInputLen {
		input = string([]rune(input)[:maxInputLen])
	}

	task, err := s.tasks.ByIDAny(ctx, taskID)
	if err != nil {
		return nil, err
	}
	topic, tasks, err := s.loadTopic(ctx, u, task.TopicID)
	if err != nil {
		return nil, err
	}
	n := 0
	for i, t := range tasks {
		if t.ID == task.ID {
			n = i + 1
		}
	}
	if n == 0 { // задача-черновик у ученика
		return nil, repo.ErrNotFound
	}

	if input == "" {
		res.Empty = true
	} else if answer.Type(task.AnswerType) == answer.Number && !answer.IsNumber(input) {
		res.NotNumber = true // «25%», «5 см», «пять» — подсказка, попытка не считается
	} else if !res.Preview && !s.throttle.Allow(u.ID.Hex()+":"+task.ID.Hex()) {
		res.TooFast = true
	} else {
		res.Correct = answer.Check(answer.Type(task.AnswerType), input, task.Answers)
		if !res.Preview {
			if err := s.record(ctx, u, task, input, res); err != nil {
				return nil, err
			}
		}
	}

	if res.View, err = s.buildView(ctx, u, topic, tasks); err != nil {
		return nil, err
	}
	res.Item = &res.View.Items[n-1]
	return res, nil
}

func (s *Solve) record(ctx context.Context, u *models.User, task *models.Task, input string, res *AnswerResult) error {
	now := time.Now().UTC()
	if err := s.progress.LogAttempt(ctx, &models.Attempt{
		UserID: u.ID, TaskID: task.ID, Answer: input, Correct: res.Correct, CreatedAt: now,
	}); err != nil {
		return err
	}
	if !res.Correct {
		return s.progress.RecordWrong(ctx, u.ID, task.ID, task.TopicID)
	}
	first, err := s.progress.RecordCorrect(ctx, u.ID, task.ID, task.TopicID, now)
	if err != nil || !first {
		return err
	}
	res.FirstSolve = true
	local := now.In(s.loc)
	sr, err := s.users.AddSolveCoin(ctx, u.ID, now, local.Format(models.DayLayout), local.AddDate(0, 0, -1).Format(models.DayLayout))
	if err != nil {
		return err
	}
	res.Coins, res.Streak, res.StreakUp = sr.Coins, sr.Streak, sr.StreakUp
	taskID := task.ID
	return s.progress.AddCoinTransaction(ctx, &models.CoinTransaction{
		UserID: u.ID, Amount: 1, Reason: models.CoinReasonTaskSolved, TaskID: &taskID, CreatedAt: now,
	})
}

// IsNotFound — для хендлеров: тема/задача не существует или недоступна ученику.
func IsNotFound(err error) bool { return errors.Is(err, repo.ErrNotFound) }
