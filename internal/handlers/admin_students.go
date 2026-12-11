package handlers

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/middleware"
	"bmath/internal/models"
	"bmath/internal/repo"
	"bmath/internal/service"
)

// --- сортировка таблиц: ?sort=ключ&dir=asc|desc ---

// readSort читает сортировку из запроса и записывает итог в q (для ссылок в заголовках).
func readSort(q url.Values, allowed map[string]bool, defKey, defDir string) (key string, desc bool) {
	key = q.Get("sort")
	if !allowed[key] {
		key = defKey
		q.Set("dir", defDir)
	}
	q.Set("sort", key)
	if d := q.Get("dir"); d != "asc" && d != "desc" {
		q.Set("dir", defDir)
	}
	return key, q.Get("dir") == "desc"
}

// sortBy сортирует строки устойчиво; desc — по убыванию.
func sortBy[T any](rows []T, desc bool, compare func(a, b T) int) {
	slices.SortStableFunc(rows, func(a, b T) int {
		if desc {
			return compare(b, a)
		}
		return compare(a, b)
	})
}

func compareNames(a, b *models.User) int {
	return cmp.Or(
		strings.Compare(strings.ToLower(a.LastName), strings.ToLower(b.LastName)),
		strings.Compare(strings.ToLower(a.FirstName), strings.ToLower(b.FirstName)),
	)
}

func compareTimes(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return a.Compare(*b)
}

// --- список учеников ---

type studentRow struct {
	models.User
	GroupName string
}

var studentSorts = map[string]bool{"name": true, "group": true, "login": true, "coins": true, "active": true}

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

	q := r.URL.Query()
	var filter *bson.ObjectID
	selected := q.Get("group")
	if id, ok := parseID(selected); ok {
		filter = &id
	} else {
		selected = ""
		q.Del("group")
	}
	search := strings.TrimSpace(q.Get("q"))
	key, desc := readSort(q, studentSorts, "name", "asc")

	users, err := h.users.ListStudents(r.Context(), filter)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	total := len(users)
	needle := strings.ToLower(strings.ReplaceAll(search, "ё", "е"))
	rows := make([]studentRow, 0, len(users))
	for _, u := range users {
		if needle != "" {
			hay := strings.ToLower(strings.ReplaceAll(u.LastName+" "+u.FirstName+" "+u.Login, "ё", "е"))
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		row := studentRow{User: u}
		if u.GroupID != nil {
			row.GroupName = names[*u.GroupID]
		}
		rows = append(rows, row)
	}

	sortBy(rows, desc, func(a, b studentRow) int {
		switch key {
		case "group":
			return cmp.Or(compareGroupNames(a.GroupName, b.GroupName), compareNames(&a.User, &b.User))
		case "login":
			return strings.Compare(a.Login, b.Login)
		case "coins":
			return cmp.Or(cmp.Compare(a.Coins, b.Coins), -compareNames(&a.User, &b.User))
		case "active":
			return compareTimes(a.LastActiveAt, b.LastActiveAt)
		}
		return compareNames(&a.User, &b.User)
	})

	h.page(w, r, http.StatusOK, "admin/students", "Ученики", map[string]any{
		"Students": rows, "Groups": groups, "Selected": selected, "Search": search,
		"Query": q, "Total": total,
	})
}

// compareGroupNames сравнивает названия групп «по-человечески»: 6А < 6Б < 10А.
func compareGroupNames(a, b string) int {
	na, ra := leadingNumber(a)
	nb, rb := leadingNumber(b)
	if na != nb {
		return cmp.Compare(na, nb)
	}
	return strings.Compare(strings.ToLower(ra), strings.ToLower(rb))
}

func leadingNumber(s string) (int, string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	n, _ := strconv.Atoi(s[:i])
	return n, s[i:]
}

// --- карточка ученика ---

func (h *Handlers) studentFromURL(w http.ResponseWriter, r *http.Request) (*models.User, bool) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return nil, false
	}
	u, err := h.students.Student(r.Context(), id)
	if errors.Is(err, repo.ErrNotFound) {
		h.NotFound(w, r)
		return nil, false
	}
	if err != nil {
		h.serverError(w, r, err)
		return nil, false
	}
	return u, true
}

func (h *Handlers) AdminStudent(w http.ResponseWriter, r *http.Request) {
	u, ok := h.studentFromURL(w, r)
	if !ok {
		return
	}
	h.renderStudentCard(w, r, http.StatusOK, u, nil)
}

// renderStudentCard показывает карточку. form != nil — значения формы после ошибки.
func (h *Handlers) renderStudentCard(w http.ResponseWriter, r *http.Request, status int, u *models.User, form map[string]any) {
	ctx := r.Context()
	groups, err := h.groups.List(ctx)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	groupName := ""
	for _, g := range groups {
		if u.GroupID != nil && g.ID == *u.GroupID {
			groupName = g.Name
		}
	}
	topics, err := h.progress.StudentTopics(ctx, u.ID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	attempts, err := h.progress.Attempts(ctx, u.ID, 100)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	coins, err := h.progress.CoinHistory(ctx, u.ID, 50)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	groupPlace, allPlace, err := h.ranking.Places(ctx, u)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	if form == nil {
		gid := ""
		if u.GroupID != nil {
			gid = u.GroupID.Hex()
		}
		form = map[string]any{"FirstName": u.FirstName, "LastName": u.LastName, "Login": u.Login, "GroupID": gid}
	}
	h.page(w, r, status, "admin/student", u.FullName(), map[string]any{
		"Student": u, "GroupName": groupName, "Groups": groups, "Form": form,
		"Summary": service.Summarize(topics), "Topics": topics,
		"Attempts": attempts, "Coins": coins, "GroupPlace": groupPlace, "AllPlace": allPlace,
	})
}

func studentURL(u *models.User) string { return "/admin/students/" + u.ID.Hex() }

func (h *Handlers) AdminStudentUpdate(w http.ResponseWriter, r *http.Request) {
	u, ok := h.studentFromURL(w, r)
	if !ok {
		return
	}
	in := service.EditStudent{
		FirstName: r.PostFormValue("firstName"),
		LastName:  r.PostFormValue("lastName"),
		Login:     r.PostFormValue("login"),
	}
	groupHex := r.PostFormValue("group")
	if id, ok := parseID(groupHex); ok {
		in.GroupID = id
	}
	err := h.students.Update(r.Context(), u.ID, in)
	if msg, isUser := userMessage(err); isUser {
		h.renderStudentCard(w, r, http.StatusUnprocessableEntity, u, map[string]any{
			"FirstName": in.FirstName, "LastName": in.LastName, "Login": in.Login,
			"GroupID": groupHex, "Error": msg,
		})
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Данные ученика сохранены")
	redirect(w, r, studentURL(u))
}

func (h *Handlers) AdminStudentCoins(w http.ResponseWriter, r *http.Request) {
	u, ok := h.studentFromURL(w, r)
	if !ok {
		return
	}
	raw := strings.ReplaceAll(strings.TrimSpace(r.PostFormValue("amount")), "−", "-")
	amount, err := strconv.Atoi(strings.TrimPrefix(raw, "+"))
	if err != nil {
		setFlash(w, "err", "Количество BCoin — целое число, например 5 или -3")
		redirect(w, r, studentURL(u)+"#coins")
		return
	}
	admin := middleware.UserFrom(r.Context())
	balance, err := h.students.AdjustCoins(r.Context(), admin, u.ID, amount, r.PostFormValue("comment"))
	if msg, isUser := userMessage(err); isUser {
		setFlash(w, "err", msg)
		redirect(w, r, studentURL(u)+"#coins")
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", fmt.Sprintf("Баланс изменён на %+d. Теперь: %d BCoin", amount, balance))
	redirect(w, r, studentURL(u)+"#coins")
}

func (h *Handlers) AdminStudentBlock(w http.ResponseWriter, r *http.Request) {
	u, ok := h.studentFromURL(w, r)
	if !ok {
		return
	}
	block := r.PostFormValue("blocked") == "1"
	if err := h.students.SetBlocked(r.Context(), u.ID, block); err != nil {
		h.serverError(w, r, err)
		return
	}
	if block {
		setFlash(w, "ok", "Ученик заблокирован: войти не сможет, в рейтинге не показывается")
	} else {
		setFlash(w, "ok", "Ученик разблокирован")
	}
	redirect(w, r, studentURL(u))
}

func (h *Handlers) AdminStudentDelete(w http.ResponseWriter, r *http.Request) {
	u, ok := h.studentFromURL(w, r)
	if !ok {
		return
	}
	if err := h.students.Delete(r.Context(), u.ID); err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", fmt.Sprintf("Ученик %s удалён вместе с прогрессом", u.FullName()))
	redirect(w, r, "/admin/students")
}
