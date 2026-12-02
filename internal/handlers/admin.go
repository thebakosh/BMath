package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/middleware"
	"bmath/internal/models"
	"bmath/internal/repo"
	"bmath/internal/service"
)

// userMessage возвращает текст ошибки для показа пользователю, если это ошибка ввода.
func userMessage(err error) (string, bool) {
	var ue service.UserError
	if !errors.As(err, &ue) {
		return "", false
	}
	return capitalize(err.Error()), true
}

func capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// --- дашборд ---

func (h *Handlers) AdminDashboard(w http.ResponseWriter, r *http.Request) {
	students, err := h.users.CountStudents(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	groups, err := h.groups.Count(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	topics, err := h.content.CountTopics(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	tasks, err := h.content.CountTasks(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "admin/dashboard", "Дашборд", map[string]any{
		"Students": students,
		"Groups":   groups,
		"Topics":   topics,
		"Tasks":    tasks,
	})
}

// --- группы ---

func (h *Handlers) AdminGroups(w http.ResponseWriter, r *http.Request) {
	h.renderGroups(w, r, http.StatusOK, "", "")
}

func (h *Handlers) renderGroups(w http.ResponseWriter, r *http.Request, status int, errMsg, name string) {
	groups, err := h.groups.ListWithCounts(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, status, "admin/groups", "Группы", map[string]any{
		"Groups": groups, "Error": errMsg, "Name": name,
	})
}

func (h *Handlers) AdminGroupCreate(w http.ResponseWriter, r *http.Request) {
	name := r.PostFormValue("name")
	g, err := h.groups.Create(r.Context(), name)
	if msg, ok := userMessage(err); ok {
		h.renderGroups(w, r, http.StatusUnprocessableEntity, msg, name)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", fmt.Sprintf("Группа «%s» создана", g.Name))
	redirect(w, r, "/admin/groups")
}

func (h *Handlers) AdminGroupRename(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return
	}
	err := h.groups.Rename(r.Context(), id, r.PostFormValue("name"))
	h.groupActionResult(w, r, err, "Группа переименована")
}

func (h *Handlers) AdminGroupDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return
	}
	err := h.groups.Delete(r.Context(), id)
	h.groupActionResult(w, r, err, "Группа удалена")
}

func (h *Handlers) groupActionResult(w http.ResponseWriter, r *http.Request, err error, okMsg string) {
	switch msg, isUser := userMessage(err); {
	case err == nil:
		setFlash(w, "ok", okMsg)
	case isUser:
		setFlash(w, "err", msg)
	case errors.Is(err, repo.ErrNotFound):
		setFlash(w, "err", "Группа не найдена")
	default:
		h.serverError(w, r, err)
		return
	}
	redirect(w, r, "/admin/groups")
}

// --- ученики ---

type studentRow struct {
	models.User
	GroupName string
}

func (h *Handlers) AdminStudents(w http.ResponseWriter, r *http.Request) {
	groups, err := h.groups.List(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	names := make(map[bson.ObjectID]string, len(groups))
	for _, g := range groups {
		names[g.ID] = g.Name
	}

	var filter *bson.ObjectID
	selected := r.URL.Query().Get("group")
	if id, ok := parseID(selected); ok {
		filter = &id
	} else {
		selected = ""
	}

	users, err := h.users.ListStudents(r.Context(), filter)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	rows := make([]studentRow, len(users))
	for i, u := range users {
		rows[i] = studentRow{User: u}
		if u.GroupID != nil {
			rows[i].GroupName = names[*u.GroupID]
		}
	}
	h.page(w, r, http.StatusOK, "admin/students", "Ученики", map[string]any{
		"Students": rows, "Groups": groups, "Selected": selected,
	})
}

func (h *Handlers) AdminStudentNewPage(w http.ResponseWriter, r *http.Request) {
	h.renderStudentNew(w, r, http.StatusOK, map[string]any{"GroupID": r.URL.Query().Get("group")})
}

func (h *Handlers) renderStudentNew(w http.ResponseWriter, r *http.Request, status int, data map[string]any) {
	groups, err := h.groups.List(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	data["Groups"] = groups
	h.page(w, r, status, "admin/student_new", "Новый ученик", data)
}

func (h *Handlers) AdminStudentNew(w http.ResponseWriter, r *http.Request) {
	in := service.NewStudent{
		FirstName: r.PostFormValue("firstName"),
		LastName:  r.PostFormValue("lastName"),
		Login:     r.PostFormValue("login"),
		Password:  strings.TrimSpace(r.PostFormValue("password")),
	}
	groupHex := r.PostFormValue("group")
	if id, ok := parseID(groupHex); ok {
		in.GroupID = id
	}

	c, err := h.students.Create(r.Context(), in)
	if msg, ok := userMessage(err); ok {
		h.renderStudentNew(w, r, http.StatusUnprocessableEntity, map[string]any{
			"Error": msg, "FirstName": in.FirstName, "LastName": in.LastName,
			"Login": in.Login, "Password": in.Password, "GroupID": groupHex,
		})
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.showCredentials(w, r, []service.Credentials{*c})
}

func (h *Handlers) AdminStudentsBulkPage(w http.ResponseWriter, r *http.Request) {
	h.renderBulk(w, r, http.StatusOK, map[string]any{"GroupID": r.URL.Query().Get("group")})
}

func (h *Handlers) renderBulk(w http.ResponseWriter, r *http.Request, status int, data map[string]any) {
	groups, err := h.groups.List(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	data["Groups"] = groups
	data["Max"] = service.MaxBulkStudents
	h.page(w, r, status, "admin/students_bulk", "Добавить списком", data)
}

func (h *Handlers) AdminStudentsBulk(w http.ResponseWriter, r *http.Request) {
	groupHex := r.PostFormValue("group")
	text := r.PostFormValue("list")
	fail := func(msg string, lineErrs []service.BulkError) {
		h.renderBulk(w, r, http.StatusUnprocessableEntity, map[string]any{
			"Error": msg, "LineErrors": lineErrs, "GroupID": groupHex, "List": text,
		})
	}

	groupID, ok := parseID(groupHex)
	if !ok {
		fail("Выберите группу", nil)
		return
	}
	lines, lineErrs := service.ParseBulk(text)
	if len(lineErrs) > 0 {
		fail("В списке есть ошибки — исправьте их, ученики ещё не созданы", lineErrs)
		return
	}
	if len(lines) == 0 {
		fail("Список пуст — вставьте учеников, по одному на строку", nil)
		return
	}

	creds, err := h.students.BulkCreate(r.Context(), groupID, lines)
	if err != nil {
		msg, isUser := userMessage(err)
		if !isUser {
			msg = "сбой при создании"
		}
		if len(creds) == 0 {
			if !isUser {
				h.serverError(w, r, err)
				return
			}
			fail(msg, nil)
			return
		}
		setFlash(w, "err", fmt.Sprintf("Создано %d из %d. Остановились на ошибке: %s", len(creds), len(lines), msg))
	}
	h.showCredentials(w, r, creds)
}

// showCredentials кладёт пароли во временное хранилище и отправляет на страницу карточек.
func (h *Handlers) showCredentials(w http.ResponseWriter, r *http.Request, creds []service.Credentials) {
	admin := middleware.UserFrom(r.Context())
	key := h.creds.Put(admin.ID, creds)
	redirect(w, r, "/admin/students/cards?batch="+key)
}

func (h *Handlers) AdminCards(w http.ResponseWriter, r *http.Request) {
	admin := middleware.UserFrom(r.Context())
	q := r.URL.Query()

	var cards []service.Credentials
	withPasswords := false
	if key := q.Get("batch"); key != "" {
		var ok bool
		cards, ok = h.creds.Get(admin.ID, key)
		if !ok {
			h.page(w, r, http.StatusGone, "error", "Карточки недоступны", map[string]any{
				"Code":    410,
				"Message": "Пароли показываются только сразу после создания (и хранятся в памяти 2 часа). Сбросьте пароль ученика, чтобы получить новую карточку.",
			})
			return
		}
		withPasswords = true
	} else {
		var ids []bson.ObjectID
		for _, v := range q["ids"] {
			for _, s := range strings.Split(v, ",") {
				if id, ok := parseID(strings.TrimSpace(s)); ok {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			setFlash(w, "err", "Отметьте учеников, для которых нужны карточки")
			redirect(w, r, "/admin/students")
			return
		}
		var err error
		if cards, err = h.students.CardsFor(r.Context(), ids); err != nil {
			h.serverError(w, r, err)
			return
		}
	}

	site := h.siteURL(r)
	var text strings.Builder
	for _, c := range cards {
		fmt.Fprintf(&text, "%s (%s)\nСайт: %s\nЛогин: %s\n", c.FullName(), c.GroupName, site, c.Login)
		if withPasswords {
			fmt.Fprintf(&text, "Пароль: %s\n", c.Password)
		}
		text.WriteString("\n")
	}

	w.Header().Set("Cache-Control", "no-store") // страница с паролями не должна оседать в кэше
	h.page(w, r, http.StatusOK, "admin/cards", "Карточки доступа", map[string]any{
		"Cards": cards, "WithPasswords": withPasswords, "SiteURL": site, "Text": text.String(),
	})
}

// AdminSuggestLogin — HTMX: подсказка логина, пока учитель вводит имя и фамилию.
func (h *Handlers) AdminSuggestLogin(w http.ResponseWriter, r *http.Request) {
	first := strings.TrimSpace(r.URL.Query().Get("firstName"))
	last := strings.TrimSpace(r.URL.Query().Get("lastName"))
	login := ""
	if first != "" || last != "" {
		var err error
		if login, err = h.students.SuggestLogin(r.Context(), first, last); err != nil {
			login = ""
		}
	}
	h.fragment(w, r, "login_hint", login)
}

func (h *Handlers) AdminResetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return
	}
	c, err := h.students.ResetPassword(r.Context(), id)
	if errors.Is(err, repo.ErrNotFound) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.showCredentials(w, r, []service.Credentials{*c})
}
