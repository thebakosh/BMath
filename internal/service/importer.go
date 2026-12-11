package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"bmath/internal/answer"
	"bmath/internal/models"
)

// MaxImportTasks — сколько задач можно загрузить за один раз.
const MaxImportTasks = 2000

// ImportTopic — тема из файла импорта вместе с её задачами.
type ImportTopic struct {
	TopicInput
	HasPublished bool // в файле явно указано, опубликована ли тема
	Tasks        []ImportTask
}

type ImportTask struct {
	Where string // «строка 5» или «тема 2, задача 3» — для сообщений об ошибках
	TaskInput
}

// ImportError — ошибка в конкретном месте файла.
type ImportError struct {
	Where  string
	Reason string
}

func (e ImportError) Error() string {
	if e.Where == "" {
		return e.Reason
	}
	return e.Where + ": " + e.Reason
}

// ParseImport разбирает файл импорта. Формат определяется по содержимому:
// начинается с «{» или «[» — JSON, иначе CSV. Ничего не записывает в базу.
//
// JSON:
//
//	{"topics": [{"title": "Дроби", "grade": 5, "description": "…", "published": true,
//	  "tasks": [{"statement": "Вычислите $\\frac12+\\frac14$", "answerType": "number",
//	             "answers": ["3/4", "0,75"], "published": true}]}]}
//
// (можно и просто массив тем). CSV — первая строка-заголовок, разделитель «,» «;» или табуляция:
//
//	тема;класс;условие;тип;ответы;опубликована
//
// Несколько ответов в CSV — через «|».
func ParseImport(data []byte) ([]ImportTopic, []ImportError) {
	data = bytes.TrimPrefix(data, []byte(bom))
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, []ImportError{{Reason: "файл пустой"}}
	}
	if !utf8.Valid(trimmed) {
		return nil, []ImportError{{Reason: "файл не в кодировке UTF-8 — сохраните его как «CSV UTF-8» или JSON"}}
	}
	var topics []ImportTopic
	var errs []ImportError
	if trimmed[0] == '{' || trimmed[0] == '[' {
		topics, errs = parseImportJSON(trimmed)
	} else {
		topics, errs = parseImportCSV(trimmed)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return validateImport(topics)
}

// --- JSON ---

// flexAnswers принимает ответы списком (["3/4", "0,75"]), строкой («3/4; 0,75») или числом.
type flexAnswers []string

func (a *flexAnswers) UnmarshalJSON(b []byte) error {
	var list []json.RawMessage
	if err := json.Unmarshal(b, &list); err != nil {
		list = []json.RawMessage{b}
	}
	*a = nil
	for _, item := range list {
		var s string
		if err := json.Unmarshal(item, &s); err == nil {
			*a = append(*a, s)
			continue
		}
		var n json.Number
		if err := json.Unmarshal(item, &n); err == nil {
			*a = append(*a, n.String())
			continue
		}
		return errors.New("ответы — строка, число или список строк")
	}
	return nil
}

type jsonTask struct {
	Statement  string      `json:"statement"`
	AnswerType string      `json:"answerType"`
	Answers    flexAnswers `json:"answers"`
	Published  *bool       `json:"published"`
}

type jsonTopic struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Grade       int        `json:"grade"`
	Published   *bool      `json:"published"`
	Tasks       []jsonTask `json:"tasks"`
}

func parseImportJSON(data []byte) ([]ImportTopic, []ImportError) {
	var list []jsonTopic
	if data[0] == '[' {
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, []ImportError{{Reason: "ошибка в JSON: " + err.Error()}}
		}
	} else {
		var doc struct {
			Topics []jsonTopic `json:"topics"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, []ImportError{{Reason: "ошибка в JSON: " + err.Error()}}
		}
		list = doc.Topics
	}
	out := make([]ImportTopic, 0, len(list))
	for i, jt := range list {
		t := ImportTopic{TopicInput: TopicInput{Title: jt.Title, Description: jt.Description, Grade: jt.Grade}}
		if jt.Published != nil {
			t.HasPublished, t.Published = true, *jt.Published
		}
		for j, task := range jt.Tasks {
			in := TaskInput{
				Statement:  task.Statement,
				AnswerType: normalizeAnswerType(task.AnswerType),
				Answers:    strings.Join(task.Answers, "\n"),
				Published:  task.Published == nil || *task.Published,
			}
			t.Tasks = append(t.Tasks, ImportTask{Where: fmt.Sprintf("тема %d, задача %d", i+1, j+1), TaskInput: in})
		}
		out = append(out, t)
	}
	return out, nil
}

// --- CSV ---

// Названия столбцов (в нижнем регистре) → поле.
var csvColumns = map[string]string{
	"тема": "topic", "topic": "topic", "title": "topic",
	"класс": "grade", "grade": "grade",
	"описание": "description", "description": "description",
	"условие": "statement", "statement": "statement", "задача": "statement",
	"тип": "type", "тип ответа": "type", "answertype": "type", "answer_type": "type", "type": "type",
	"ответ": "answers", "ответы": "answers", "answer": "answers", "answers": "answers",
	"опубликована": "published", "published": "published",
}

func parseImportCSV(data []byte) ([]ImportTopic, []ImportError) {
	header, _, _ := bytes.Cut(data, []byte("\n"))
	sep := ','
	best := bytes.Count(header, []byte(","))
	for _, c := range []rune{';', '\t'} {
		if n := bytes.Count(header, []byte(string(c))); n > best {
			sep, best = c, n
		}
	}
	rd := csv.NewReader(bytes.NewReader(data))
	rd.Comma = sep
	rd.FieldsPerRecord = -1
	rd.LazyQuotes = true

	head, err := rd.Read()
	if err != nil {
		return nil, []ImportError{{Reason: "не удалось прочитать заголовок CSV: " + err.Error()}}
	}
	col := map[string]int{}
	for i, name := range head {
		if field, ok := csvColumns[strings.ToLower(strings.TrimSpace(name))]; ok {
			col[field] = i
		}
	}
	for _, need := range []string{"topic", "grade", "statement", "answers"} {
		if _, ok := col[need]; !ok {
			return nil, []ImportError{{Where: "заголовок", Reason: "нужны столбцы: тема, класс, условие, ответы (необязательные: тип, описание, опубликована)"}}
		}
	}

	var topics []ImportTopic
	index := map[string]int{} // тема+класс → индекс в topics
	var errs []ImportError
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			errs = append(errs, ImportError{Reason: "ошибка в CSV: " + err.Error()})
			if len(errs) > 20 {
				break
			}
			continue
		}
		line, _ := rd.FieldPos(0) // настоящий номер строки: пустые строки reader пропускает
		where := fmt.Sprintf("строка %d", line)
		get := func(field string) string {
			if i, ok := col[field]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue // пустая строка
		}
		grade, err := strconv.Atoi(get("grade"))
		if err != nil {
			errs = append(errs, ImportError{Where: where, Reason: fmt.Sprintf("класс «%s» — не число", get("grade"))})
			continue
		}
		published, ok := parseBool(get("published"), true)
		if !ok {
			errs = append(errs, ImportError{Where: where, Reason: "«опубликована» — да/нет"})
			continue
		}
		title := cleanName(get("topic"))
		key := strings.ToLower(title) + "|" + strconv.Itoa(grade)
		ti, exists := index[key]
		if !exists {
			ti = len(topics)
			index[key] = ti
			topics = append(topics, ImportTopic{TopicInput: TopicInput{Title: title, Grade: grade}})
		}
		if d := get("description"); d != "" && topics[ti].Description == "" {
			topics[ti].Description = d
		}
		topics[ti].Tasks = append(topics[ti].Tasks, ImportTask{Where: where, TaskInput: TaskInput{
			Statement:  get("statement"),
			AnswerType: normalizeAnswerType(get("type")),
			Answers:    strings.ReplaceAll(get("answers"), "|", "\n"),
			Published:  published,
		}})
	}
	return topics, errs
}

func normalizeAnswerType(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "number", "число", "num":
		return string(answer.Number)
	case "text", "текст", "слово":
		return string(answer.Text)
	}
	return s // validate() сообщит об ошибке
}

func parseBool(s string, def bool) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return def, true
	case "1", "true", "да", "yes", "+", "y", "д":
		return true, true
	case "0", "false", "нет", "no", "-", "n", "н":
		return false, true
	}
	return false, false
}

// validateImport проверяет темы и задачи теми же правилами, что и формы админки.
func validateImport(topics []ImportTopic) ([]ImportTopic, []ImportError) {
	var errs []ImportError
	total := 0
	for i := range topics {
		t := &topics[i]
		where := fmt.Sprintf("тема «%s»", t.Title)
		if t.Title == "" {
			where = fmt.Sprintf("тема %d", i+1)
		}
		if err := t.TopicInput.validate(); err != nil {
			errs = append(errs, ImportError{Where: where, Reason: err.Error()})
		}
		if len(t.Tasks) == 0 {
			errs = append(errs, ImportError{Where: where, Reason: "нет задач"})
		}
		for j := range t.Tasks {
			if _, err := t.Tasks[j].TaskInput.validate(); err != nil {
				errs = append(errs, ImportError{Where: t.Tasks[j].Where, Reason: err.Error()})
			}
		}
		total += len(t.Tasks)
	}
	if total > MaxImportTasks {
		errs = append(errs, ImportError{Reason: fmt.Sprintf("за раз можно загрузить не больше %d задач", MaxImportTasks)})
	}
	if len(errs) > 20 {
		errs = append(errs[:20], ImportError{Reason: fmt.Sprintf("…и ещё %d ошибок", len(errs)-20)})
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return topics, nil
}

// ImportResult — итог импорта.
type ImportResult struct {
	TopicsCreated int
	TopicsMatched int // задачи добавлены в уже существующие темы
	TasksCreated  int
}

// Import записывает разобранные темы. Тема с тем же названием и классом уже есть — задачи
// добавляются в её конец; иначе тема создаётся (опубликованной, если так указано в файле
// или включено publishNew). Файл должен быть проверен ParseImport.
func (s *Content) Import(ctx context.Context, topics []ImportTopic, publishNew bool) (*ImportResult, error) {
	existing, err := s.topics.List(ctx, false)
	if err != nil {
		return nil, err
	}
	byKey := map[string]*models.Topic{}
	for i := range existing {
		t := &existing[i]
		byKey[strings.ToLower(cleanName(t.Title))+"|"+strconv.Itoa(t.Grade)] = t
	}
	res := &ImportResult{}
	for _, it := range topics {
		key := strings.ToLower(it.Title) + "|" + strconv.Itoa(it.Grade)
		topic, ok := byKey[key]
		if ok {
			res.TopicsMatched++
		} else {
			in := it.TopicInput
			if !it.HasPublished {
				in.Published = publishNew
			}
			if topic, err = s.CreateTopic(ctx, in); err != nil {
				return res, fmt.Errorf("тема «%s»: %w", it.Title, err)
			}
			byKey[key] = topic
			res.TopicsCreated++
		}
		for _, task := range it.Tasks {
			if _, err := s.CreateTask(ctx, topic.ID, task.TaskInput); err != nil {
				return res, fmt.Errorf("%s: %w", task.Where, err)
			}
			res.TasksCreated++
		}
	}
	return res, nil
}
