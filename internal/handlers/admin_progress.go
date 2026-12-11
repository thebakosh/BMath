package handlers

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/middleware"
	"bmath/internal/service"
)

// --- дашборд ---

func (h *Handlers) AdminDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	students, err := h.users.CountStudents(ctx)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	groups, err := h.groups.Count(ctx)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	topics, err := h.content.CountTopics(ctx)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	tasks, err := h.content.CountTasks(ctx)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	activity, err := h.progress.Activity(ctx, time.Now(), h.loc)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "admin/dashboard", "Дашборд", map[string]any{
		"Students": students, "Groups": groups, "Topics": topics, "Tasks": tasks,
		"Activity": activity,
	})
}

// --- прогресс учеников: матрица «ученики × темы» или таблица по одной теме ---

var (
	matrixSorts = map[string]bool{"name": true, "group": true, "percent": true}
	topicSorts  = map[string]bool{"name": true, "group": true, "solved": true, "percent": true, "attempts": true, "active": true}
)

func (h *Handlers) AdminProgress(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	groups, err := h.groups.List(ctx)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	byGrade, err := h.content.ListTopics(ctx)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	// в фильтре — только темы, которые видят ученики
	var topicOptions []service.TopicWithCounts
	for _, g := range byGrade {
		for _, t := range g.Topics {
			if t.Published && t.Tasks.Published > 0 {
				topicOptions = append(topicOptions, t)
			}
		}
	}

	var groupID, topicID *bson.ObjectID
	if id, ok := parseID(q.Get("group")); ok {
		groupID = &id
	} else {
		q.Del("group")
	}
	if id, ok := parseID(q.Get("topic")); ok {
		topicID = &id
	} else {
		q.Del("topic")
	}

	m, err := h.progress.Matrix(ctx, groupID, topicID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}

	rows := m.Rows
	if topicID != nil && len(m.Topics) == 1 {
		key, desc := readSort(q, topicSorts, "percent", "desc")
		sortBy(rows, desc, func(a, b service.MatrixRow) int {
			ca, cb := a.Cells[0], b.Cells[0]
			switch key {
			case "name":
				return compareNames(&a.Student, &b.Student)
			case "group":
				return cmp.Or(compareGroupNames(a.GroupName, b.GroupName), compareNames(&a.Student, &b.Student))
			case "solved", "percent":
				return cmp.Or(cmp.Compare(ca.Solved, cb.Solved), -compareNames(&a.Student, &b.Student))
			case "attempts":
				return cmp.Or(cmp.Compare(ca.Attempts, cb.Attempts), -compareNames(&a.Student, &b.Student))
			case "active":
				return compareTimes(ca.LastAt, cb.LastAt)
			}
			return 0
		})
	} else {
		key, desc := readSort(q, matrixSorts, "name", "asc")
		sortBy(rows, desc, func(a, b service.MatrixRow) int {
			switch key {
			case "group":
				return cmp.Or(compareGroupNames(a.GroupName, b.GroupName), compareNames(&a.Student, &b.Student))
			case "percent":
				return cmp.Or(cmp.Compare(a.Summary.Percent(), b.Summary.Percent()),
					cmp.Compare(a.Summary.Solved, b.Summary.Solved), -compareNames(&a.Student, &b.Student))
			}
			return compareNames(&a.Student, &b.Student)
		})
	}

	h.page(w, r, http.StatusOK, "admin/progress", "Прогресс учеников", map[string]any{
		"Matrix": m, "Rows": rows, "Groups": groups, "TopicOptions": topicOptions,
		"Group": q.Get("group"), "Topic": q.Get("topic"), "Query": q,
		"TopicMode": topicID != nil,
	})
}

// --- лидерборд для учителя ---

func (h *Handlers) AdminLeaderboard(w http.ResponseWriter, r *http.Request) {
	groups, err := h.groups.List(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	var groupID *bson.ObjectID
	selected := r.URL.Query().Get("group")
	if id, ok := parseID(selected); ok {
		groupID = &id
	} else {
		selected = ""
	}
	board, err := h.ranking.ForAdmin(r.Context(), groupID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	groupName := ""
	for _, g := range groups {
		if g.ID.Hex() == selected {
			groupName = g.Name
		}
	}
	h.page(w, r, http.StatusOK, "admin/leaderboard", "Рейтинг", map[string]any{
		"Board": board, "Groups": groups, "Selected": selected, "GroupName": groupName,
	})
}

func (h *Handlers) AdminLeaderboardReset(w http.ResponseWriter, r *http.Request) {
	var groupID *bson.ObjectID
	back := "/admin/leaderboard"
	if id, ok := parseID(r.PostFormValue("group")); ok {
		groupID = &id
		back += "?group=" + id.Hex()
	}
	if r.PostFormValue("confirm") != "СБРОС" {
		setFlash(w, "err", "Рейтинг не сброшен: для подтверждения введите слово СБРОС")
		redirect(w, r, back)
		return
	}
	n, err := h.ranking.Reset(r.Context(), middleware.UserFrom(r.Context()), groupID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", fmt.Sprintf("Рейтинг сброшен: обнулён баланс у %d %s. Решённые задачи остаются решёнными.",
		n, plural(n, "ученика", "учеников", "учеников")))
	redirect(w, r, back)
}

// --- импорт задач ---

const maxImportSize = 4 << 20

func (h *Handlers) AdminImportPage(w http.ResponseWriter, r *http.Request) {
	h.page(w, r, http.StatusOK, "admin/import", "Импорт задач", map[string]any{"Max": service.MaxImportTasks})
}

func (h *Handlers) AdminImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportSize+1<<20)
	fail := func(msg string, errs []service.ImportError, text string) {
		h.page(w, r, http.StatusUnprocessableEntity, "admin/import", "Импорт задач", map[string]any{
			"Max": service.MaxImportTasks, "Error": msg, "Errors": errs, "Text": text,
			"PublishNew": r.PostFormValue("publishNew") != "",
		})
	}
	if err := r.ParseMultipartForm(maxImportSize); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail("Файл слишком большой (максимум 4 МБ)", nil, "")
			return
		}
		if !errors.Is(err, http.ErrNotMultipart) {
			fail("Не удалось прочитать форму: "+err.Error(), nil, "")
			return
		}
	}
	text := r.PostFormValue("text")
	data := []byte(text)
	if f, _, err := r.FormFile("file"); err == nil {
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, maxImportSize+1))
		if err != nil {
			h.serverError(w, r, err)
			return
		}
		if len(b) > maxImportSize {
			fail("Файл слишком большой (максимум 4 МБ)", nil, text)
			return
		}
		if len(bytes.TrimSpace(b)) > 0 {
			data = b
		}
	}
	if strings.TrimSpace(string(data)) == "" {
		fail("Выберите файл или вставьте данные в поле", nil, text)
		return
	}

	topics, errs := service.ParseImport(data)
	if len(errs) > 0 {
		fail("В файле есть ошибки — исправьте их, ничего не загружено", errs, text)
		return
	}
	res, err := h.content.Import(r.Context(), topics, r.PostFormValue("publishNew") != "")
	if err != nil {
		if msg, ok := userMessage(err); ok {
			fail(msg, nil, text)
			return
		}
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", fmt.Sprintf("Импорт завершён: %d %s, новых тем — %d, дополнено существующих — %d",
		res.TasksCreated, plural(res.TasksCreated, "задача", "задачи", "задач"), res.TopicsCreated, res.TopicsMatched))
	redirect(w, r, "/admin/topics")
}

// --- бэкап ---

// AdminExport отдаёт всю базу одним JSON-файлом (Atlas Free бэкапы не делает).
func (h *Handlers) AdminExport(w http.ResponseWriter, r *http.Request) {
	name := "bmath-backup-" + time.Now().In(h.loc).Format("2006-01-02") + ".json"
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := h.export(r.Context(), w); err != nil {
		// заголовки уже отправлены — остаётся только записать в лог (файл будет битым JSON)
		slog.Error("экспорт базы", "err", err)
	}
}
