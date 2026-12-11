package service

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/models"
	"bmath/internal/repo"
)

// Состояние темы у ученика.
const (
	TopicStateNew      = "new"      // не начата
	TopicStateProgress = "progress" // в процессе
	TopicStateDone     = "done"     // завершена
)

// Progress — прогресс учеников по темам: для страниц ученика и для учителя.
type Progress struct {
	topics   *repo.Topics
	tasks    *repo.Tasks
	progress *repo.Progress
	users    *repo.Users
	groups   *repo.Groups
}

func NewProgress(topics *repo.Topics, tasks *repo.Tasks, progress *repo.Progress, users *repo.Users, groups *repo.Groups) *Progress {
	return &Progress{topics: topics, tasks: tasks, progress: progress, users: users, groups: groups}
}

// TopicProgress — тема и прогресс по ней одного ученика.
type TopicProgress struct {
	models.Topic
	Total    int // опубликованных задач
	Solved   int
	Started  int // открытых задач (отложенные + решённые)
	Attempts int
	LastAt   *time.Time
}

func (t TopicProgress) Percent() int { return percent(t.Solved, t.Total) }

func (t TopicProgress) State() string {
	switch {
	case t.Total > 0 && t.Solved >= t.Total:
		return TopicStateDone
	case t.Started > 0:
		return TopicStateProgress
	}
	return TopicStateNew
}

func percent(a, b int) int {
	if b <= 0 {
		return 0
	}
	return a * 100 / b
}

// GradeTopics — темы одного класса.
type GradeTopics struct {
	Grade  int
	Topics []TopicProgress
}

// ByGrade группирует темы (уже отсортированные по классу) по классам.
func ByGrade(list []TopicProgress) []GradeTopics {
	var out []GradeTopics
	for _, t := range list {
		if len(out) == 0 || out[len(out)-1].Grade != t.Grade {
			out = append(out, GradeTopics{Grade: t.Grade})
		}
		last := &out[len(out)-1]
		last.Topics = append(last.Topics, t)
	}
	return out
}

// visibleTopics — опубликованные темы, в которых есть опубликованные задачи, в порядке показа.
// Total у каждой заполнен, прогресс — нулевой.
func (s *Progress) visibleTopics(ctx context.Context) ([]TopicProgress, error) {
	topics, err := s.topics.List(ctx, true)
	if err != nil {
		return nil, err
	}
	counts, err := s.tasks.CountByTopic(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TopicProgress, 0, len(topics))
	for _, t := range topics {
		if n := counts[t.ID].Published; n > 0 {
			out = append(out, TopicProgress{Topic: t, Total: n})
		}
	}
	return out, nil
}

// fill дополняет темы статистикой одного ученика.
func fill(list []TopicProgress, stats map[bson.ObjectID]repo.TopicStat) []TopicProgress {
	out := make([]TopicProgress, len(list))
	for i, t := range list {
		if st, ok := stats[t.ID]; ok {
			t.Solved, t.Started, t.Attempts, t.LastAt = min(st.Solved, t.Total), st.Started, st.Attempts, st.LastAt
		}
		out[i] = t
	}
	return out
}

// StudentTopics — все видимые ученику темы с его прогрессом.
func (s *Progress) StudentTopics(ctx context.Context, userID bson.ObjectID) ([]TopicProgress, error) {
	list, err := s.visibleTopics(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.progress.TopicStats(ctx, bson.M{"userId": userID})
	if err != nil {
		return nil, err
	}
	stats := make(map[bson.ObjectID]repo.TopicStat, len(rows))
	for _, r := range rows {
		stats[r.TopicID] = r
	}
	return fill(list, stats), nil
}

// Summary — итоги ученика по всем темам.
type Summary struct {
	Topics     []TopicProgress
	Solved     int
	Total      int
	TopicsDone int
	Attempts   int
}

func (s Summary) Percent() int { return percent(s.Solved, s.Total) }

func Summarize(topics []TopicProgress) Summary {
	sum := Summary{Topics: topics}
	for _, t := range topics {
		sum.Solved += t.Solved
		sum.Total += t.Total
		sum.Attempts += t.Attempts
		if t.State() == TopicStateDone {
			sum.TopicsDone++
		}
	}
	return sum
}

// PendingTask — отложенная задача (открыта, но не решена).
type PendingTask struct {
	TopicID    bson.ObjectID
	TopicTitle string
	N          int // номер задачи в теме
	Statement  string
}

// Home — данные для главной ученика.
type Home struct {
	Continue *TopicProgress // последняя незавершённая тема, где ученик решал
	Pending  []PendingTask
	Summary  Summary
}

const maxPending = 8

func (s *Progress) Home(ctx context.Context, userID bson.ObjectID) (*Home, error) {
	topics, err := s.StudentTopics(ctx, userID)
	if err != nil {
		return nil, err
	}
	h := &Home{Summary: Summarize(topics)}
	byID := make(map[bson.ObjectID]*TopicProgress, len(topics))
	for i := range topics {
		byID[topics[i].ID] = &topics[i]
	}

	recent, err := s.progress.Recent(ctx, userID, "", 50)
	if err != nil {
		return nil, err
	}
	for _, st := range recent {
		if t, ok := byID[st.TopicID]; ok && t.State() != TopicStateDone {
			h.Continue = t
			break
		}
	}

	skipped, err := s.progress.Recent(ctx, userID, models.StatusSkipped, 50)
	if err != nil || len(skipped) == 0 {
		return h, err
	}
	var topicIDs []bson.ObjectID
	seen := map[bson.ObjectID]bool{}
	for _, st := range skipped {
		if _, ok := byID[st.TopicID]; ok && !seen[st.TopicID] {
			seen[st.TopicID] = true
			topicIDs = append(topicIDs, st.TopicID)
		}
	}
	if len(topicIDs) == 0 {
		return h, nil
	}
	tasks, err := s.tasks.ListByTopics(ctx, topicIDs, true)
	if err != nil {
		return nil, err
	}
	// номер задачи в теме = позиция среди опубликованных задач (как в ряду кружков)
	type pos struct {
		n    int
		task models.Task
	}
	num := map[bson.ObjectID]pos{}
	counter := map[bson.ObjectID]int{}
	for _, t := range tasks {
		counter[t.TopicID]++
		num[t.ID] = pos{counter[t.TopicID], t}
	}
	for _, st := range skipped {
		p, ok := num[st.TaskID]
		if !ok {
			continue // задача снята с публикации
		}
		h.Pending = append(h.Pending, PendingTask{
			TopicID: st.TopicID, TopicTitle: byID[st.TopicID].Title, N: p.n, Statement: p.task.Statement,
		})
		if len(h.Pending) == maxPending {
			break
		}
	}
	return h, nil
}

// --- для учителя ---

// MatrixRow — ученик и его прогресс по каждой теме матрицы (в том же порядке, что Matrix.Topics).
type MatrixRow struct {
	Student   models.User
	GroupName string
	Cells     []TopicProgress
	Summary   Summary
}

type Matrix struct {
	Topics []TopicProgress // заголовки столбцов (без прогресса)
	Rows   []MatrixRow
}

// Matrix — прогресс учеников (группы или всех) по темам (одной или всем видимым).
func (s *Progress) Matrix(ctx context.Context, groupID, topicID *bson.ObjectID) (*Matrix, error) {
	topics, err := s.visibleTopics(ctx)
	if err != nil {
		return nil, err
	}
	if topicID != nil {
		var one []TopicProgress
		for _, t := range topics {
			if t.ID == *topicID {
				one = append(one, t)
			}
		}
		topics = one
	}
	students, err := s.users.ListStudents(ctx, groupID)
	if err != nil {
		return nil, err
	}
	groups, err := s.groups.List(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[bson.ObjectID]string, len(groups))
	for _, g := range groups {
		names[g.ID] = g.Name
	}

	m := &Matrix{Topics: topics}
	if len(students) == 0 || len(topics) == 0 {
		for _, u := range students {
			m.Rows = append(m.Rows, MatrixRow{Student: u, GroupName: groupName(names, u.GroupID)})
		}
		return m, nil
	}
	ids := make([]bson.ObjectID, len(students))
	for i, u := range students {
		ids[i] = u.ID
	}
	match := bson.M{"userId": bson.M{"$in": ids}}
	if topicID != nil {
		match["topicId"] = *topicID
	}
	rows, err := s.progress.TopicStats(ctx, match)
	if err != nil {
		return nil, err
	}
	stats := make(map[bson.ObjectID]map[bson.ObjectID]repo.TopicStat, len(students))
	for _, r := range rows {
		if stats[r.UserID] == nil {
			stats[r.UserID] = map[bson.ObjectID]repo.TopicStat{}
		}
		stats[r.UserID][r.TopicID] = r
	}
	for _, u := range students {
		cells := fill(topics, stats[u.ID])
		m.Rows = append(m.Rows, MatrixRow{
			Student: u, GroupName: groupName(names, u.GroupID), Cells: cells, Summary: Summarize(cells),
		})
	}
	return m, nil
}

func groupName(names map[bson.ObjectID]string, id *bson.ObjectID) string {
	if id == nil {
		return ""
	}
	return names[*id]
}

// AttemptRow — попытка ученика с контекстом задачи (для карточки ученика).
type AttemptRow struct {
	models.Attempt
	Task  *models.Task  // nil — задача удалена
	Topic *models.Topic // nil — тема удалена
}

func (s *Progress) Attempts(ctx context.Context, userID bson.ObjectID, limit int64) ([]AttemptRow, error) {
	attempts, err := s.progress.AttemptsByUser(ctx, userID, limit)
	if err != nil || len(attempts) == 0 {
		return nil, err
	}
	var ids []bson.ObjectID
	seen := map[bson.ObjectID]bool{}
	for _, a := range attempts {
		if !seen[a.TaskID] {
			seen[a.TaskID] = true
			ids = append(ids, a.TaskID)
		}
	}
	tasks, err := s.tasks.ByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	topics, err := s.topics.List(ctx, false)
	if err != nil {
		return nil, err
	}
	taskByID := make(map[bson.ObjectID]*models.Task, len(tasks))
	for i := range tasks {
		taskByID[tasks[i].ID] = &tasks[i]
	}
	topicByID := make(map[bson.ObjectID]*models.Topic, len(topics))
	for i := range topics {
		topicByID[topics[i].ID] = &topics[i]
	}
	out := make([]AttemptRow, len(attempts))
	for i, a := range attempts {
		out[i] = AttemptRow{Attempt: a, Task: taskByID[a.TaskID]}
		if out[i].Task != nil {
			out[i].Topic = topicByID[out[i].Task.TopicID]
		}
	}
	return out, nil
}

func (s *Progress) CoinHistory(ctx context.Context, userID bson.ObjectID, limit int64) ([]models.CoinTransaction, error) {
	return s.progress.CoinHistory(ctx, userID, limit)
}

// Activity — сводка активности для дашборда учителя.
type Activity struct {
	SolvedToday   int
	SolvedWeek    int
	AttemptsToday int
	ActiveToday   int
	Days          []DayCount // последние 7 дней, по возрастанию даты
	MaxDay        int
}

type DayCount struct {
	Date time.Time
	N    int
}

func (s *Progress) Activity(ctx context.Context, now time.Time, loc *time.Location) (*Activity, error) {
	now = now.In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	weekStart := today.AddDate(0, 0, -6)
	a := &Activity{}
	counts := []struct {
		dst *int
		fn  func() (int64, error)
	}{
		{&a.SolvedToday, func() (int64, error) { return s.progress.CountSolvedSince(ctx, today) }},
		{&a.SolvedWeek, func() (int64, error) { return s.progress.CountSolvedSince(ctx, weekStart) }},
		{&a.AttemptsToday, func() (int64, error) { return s.progress.CountAttemptsSince(ctx, today) }},
		{&a.ActiveToday, func() (int64, error) { return s.users.CountActiveSince(ctx, today) }},
	}
	for _, c := range counts {
		n, err := c.fn()
		if err != nil {
			return nil, err
		}
		*c.dst = int(n)
	}
	perDay, err := s.progress.SolvedPerDay(ctx, weekStart, loc.String())
	if err != nil {
		return nil, err
	}
	for d := weekStart; !d.After(today); d = d.AddDate(0, 0, 1) {
		n := perDay[d.Format("2006-01-02")]
		a.Days = append(a.Days, DayCount{Date: d, N: n})
		a.MaxDay = max(a.MaxDay, n)
	}
	return a, nil
}
