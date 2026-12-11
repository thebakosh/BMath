package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/answer"
	"bmath/internal/models"
	"bmath/internal/repo"
)

const (
	MinGrade        = 5
	MaxGrade        = 11
	maxTitleLen     = 120
	maxDescLen      = 1000
	maxStatementLen = 5000
	maxAnswers      = 20
	maxAnswerLen    = 100
)

var (
	ErrTopicTitleRequired = UserError("введите название темы")
	ErrTopicTitleTooLong  = UserError(fmt.Sprintf("название темы — не длиннее %d символов", maxTitleLen))
	ErrTopicDescTooLong   = UserError(fmt.Sprintf("описание — не длиннее %d символов", maxDescLen))
	ErrTopicGrade         = UserError(fmt.Sprintf("класс — от %d до %d", MinGrade, MaxGrade))
	ErrOrderInvalid       = UserError("порядок — целое число от 1 до 9999")
	ErrStatementRequired  = UserError("введите условие задачи")
	ErrStatementTooLong   = UserError(fmt.Sprintf("условие — не длиннее %d символов", maxStatementLen))
	ErrAnswerTypeInvalid  = UserError("выберите тип ответа: число или текст")
	ErrAnswersRequired    = UserError("укажите хотя бы один правильный ответ")
	ErrTooManyAnswers     = UserError(fmt.Sprintf("не больше %d вариантов ответа", maxAnswers))
	ErrAnswerTooLong      = UserError(fmt.Sprintf("ответ — не длиннее %d символов", maxAnswerLen))
)

type Content struct {
	topics   *repo.Topics
	tasks    *repo.Tasks
	progress *repo.Progress
}

func NewContent(topics *repo.Topics, tasks *repo.Tasks, progress *repo.Progress) *Content {
	return &Content{topics: topics, tasks: tasks, progress: progress}
}

// --- темы ---

type TopicInput struct {
	Title       string
	Description string
	Grade       int
	Order       int // 0 — в конец списка класса
	Published   bool
}

func (in *TopicInput) validate() error {
	in.Title = cleanName(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	switch {
	case in.Title == "":
		return ErrTopicTitleRequired
	case utf8.RuneCountInString(in.Title) > maxTitleLen:
		return ErrTopicTitleTooLong
	case utf8.RuneCountInString(in.Description) > maxDescLen:
		return ErrTopicDescTooLong
	case in.Grade < MinGrade || in.Grade > MaxGrade:
		return ErrTopicGrade
	case in.Order < 0 || in.Order > 9999:
		return ErrOrderInvalid
	}
	return nil
}

// TopicWithCounts — тема и количество задач в ней (для списка в админке).
type TopicWithCounts struct {
	models.Topic
	Tasks repo.TaskCounts
}

// TopicsByGrade — темы одного класса.
type TopicsByGrade struct {
	Grade  int
	Topics []TopicWithCounts
}

func (s *Content) ListTopics(ctx context.Context) ([]TopicsByGrade, error) {
	topics, err := s.topics.List(ctx, false)
	if err != nil {
		return nil, err
	}
	counts, err := s.tasks.CountByTopic(ctx)
	if err != nil {
		return nil, err
	}
	var out []TopicsByGrade
	for _, t := range topics {
		if len(out) == 0 || out[len(out)-1].Grade != t.Grade {
			out = append(out, TopicsByGrade{Grade: t.Grade})
		}
		last := &out[len(out)-1]
		last.Topics = append(last.Topics, TopicWithCounts{Topic: t, Tasks: counts[t.ID]})
	}
	return out, nil
}

func (s *Content) Topic(ctx context.Context, id bson.ObjectID) (*models.Topic, error) {
	return s.topics.ByID(ctx, id)
}

func (s *Content) CreateTopic(ctx context.Context, in TopicInput) (*models.Topic, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	if in.Order == 0 {
		var err error
		if in.Order, err = s.topics.NextOrder(ctx, in.Grade); err != nil {
			return nil, err
		}
	}
	t := &models.Topic{
		Title: in.Title, Description: in.Description, Grade: in.Grade,
		Order: in.Order, Published: in.Published,
	}
	return t, s.topics.Create(ctx, t)
}

func (s *Content) UpdateTopic(ctx context.Context, id bson.ObjectID, in TopicInput) error {
	if err := in.validate(); err != nil {
		return err
	}
	if in.Order == 0 {
		in.Order = 1
	}
	return s.topics.Update(ctx, &models.Topic{
		ID: id, Title: in.Title, Description: in.Description, Grade: in.Grade,
		Order: in.Order, Published: in.Published,
	})
}

// DeleteTopic удаляет тему вместе с её задачами, статусами и попытками учеников
// (заработанные BCoin остаются). Возвращает число удалённых задач.
func (s *Content) DeleteTopic(ctx context.Context, id bson.ObjectID) (int64, error) {
	if _, err := s.topics.ByID(ctx, id); err != nil {
		return 0, err
	}
	tasks, err := s.tasks.ListByTopic(ctx, id, false)
	if err != nil {
		return 0, err
	}
	ids := make([]bson.ObjectID, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	if err := s.progress.DeleteForTasks(ctx, ids); err != nil {
		return 0, err
	}
	n, err := s.tasks.DeleteByTopic(ctx, id)
	if err != nil {
		return 0, err
	}
	return n, s.topics.Delete(ctx, id)
}

func (s *Content) CountTopics(ctx context.Context) (int64, error) { return s.topics.Count(ctx) }
func (s *Content) CountTasks(ctx context.Context) (int64, error)  { return s.tasks.Count(ctx) }

// --- задачи ---

type TaskInput struct {
	Statement  string
	AnswerType string
	Answers    string // по одному на строку или через «;»
	Order      int    // 0 — в конец темы
	Published  bool
}

// ParseAnswers разбивает список ответов: по строкам и по «;». Запятая не разделитель —
// она бывает в десятичных дробях («0,5»). Пустые и повторы отбрасываются.
func ParseAnswers(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' || r == ';' }) {
		a := strings.TrimSpace(part)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}

func (in *TaskInput) validate() ([]string, error) {
	in.Statement = strings.TrimSpace(strings.ReplaceAll(in.Statement, "\r\n", "\n"))
	switch {
	case in.Statement == "":
		return nil, ErrStatementRequired
	case utf8.RuneCountInString(in.Statement) > maxStatementLen:
		return nil, ErrStatementTooLong
	case !answer.Type(in.AnswerType).Valid():
		return nil, ErrAnswerTypeInvalid
	case in.Order < 0 || in.Order > 9999:
		return nil, ErrOrderInvalid
	}
	answers := ParseAnswers(in.Answers)
	switch {
	case len(answers) == 0:
		return nil, ErrAnswersRequired
	case len(answers) > maxAnswers:
		return nil, ErrTooManyAnswers
	}
	for _, a := range answers {
		if utf8.RuneCountInString(a) > maxAnswerLen {
			return nil, ErrAnswerTooLong
		}
		if answer.Type(in.AnswerType) == answer.Number {
			if _, ok := answer.ParseNumber(a); !ok {
				return nil, UserError(fmt.Sprintf("«%s» — не число. Допустимо: 5, -2, 0,75, 3/4", a))
			}
		}
	}
	return answers, nil
}

func (s *Content) Tasks(ctx context.Context, topicID bson.ObjectID) ([]models.Task, error) {
	return s.tasks.ListByTopic(ctx, topicID, false)
}

func (s *Content) Task(ctx context.Context, topicID, id bson.ObjectID) (*models.Task, error) {
	return s.tasks.ByID(ctx, topicID, id)
}

func (s *Content) CreateTask(ctx context.Context, topicID bson.ObjectID, in TaskInput) (*models.Task, error) {
	answers, err := in.validate()
	if err != nil {
		return nil, err
	}
	if _, err := s.topics.ByID(ctx, topicID); err != nil {
		return nil, err
	}
	if in.Order == 0 {
		if in.Order, err = s.tasks.NextOrder(ctx, topicID); err != nil {
			return nil, err
		}
	}
	t := &models.Task{
		TopicID: topicID, Order: in.Order, Statement: in.Statement,
		AnswerType: in.AnswerType, Answers: answers, Published: in.Published,
	}
	return t, s.tasks.Create(ctx, t)
}

func (s *Content) UpdateTask(ctx context.Context, topicID, id bson.ObjectID, in TaskInput) error {
	answers, err := in.validate()
	if err != nil {
		return err
	}
	if in.Order == 0 {
		in.Order = 1
	}
	return s.tasks.Update(ctx, &models.Task{
		ID: id, TopicID: topicID, Order: in.Order, Statement: in.Statement,
		AnswerType: in.AnswerType, Answers: answers, Published: in.Published,
	})
}

func (s *Content) DeleteTask(ctx context.Context, topicID, id bson.ObjectID) error {
	if err := s.tasks.Delete(ctx, topicID, id); err != nil {
		return err
	}
	return s.progress.DeleteForTasks(ctx, []bson.ObjectID{id})
}

// MoveTask сдвигает задачу на одну позицию вверх (delta=-1) или вниз (delta=+1)
// и перенумеровывает задачи темы подряд: 1, 2, 3…
func (s *Content) MoveTask(ctx context.Context, topicID, id bson.ObjectID, delta int) error {
	tasks, err := s.tasks.ListByTopic(ctx, topicID, false)
	if err != nil {
		return err
	}
	idx := -1
	for i, t := range tasks {
		if t.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return repo.ErrNotFound
	}
	j := idx + delta
	if j < 0 || j >= len(tasks) {
		return nil // уже первая или последняя
	}
	tasks[idx], tasks[j] = tasks[j], tasks[idx]
	for i, t := range tasks {
		if t.Order != i+1 {
			if err := s.tasks.SetOrder(ctx, t.ID, i+1); err != nil {
				return err
			}
		}
	}
	return nil
}
