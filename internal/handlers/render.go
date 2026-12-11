package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/middleware"
	"bmath/internal/models"
)

// Page — данные, общие для всех страниц.
type Page struct {
	Title string
	User  *models.User
	Flash *Flash
	Path  string
	Data  map[string]any
}

type Flash struct {
	Kind string // "ok" | "err"
	Text string
}

// Renderer хранит по набору шаблонов на каждую страницу: layout + partials + страница.
type Renderer struct {
	pages map[string]*template.Template
	base  *template.Template // layout + partials — для HTMX-фрагментов
}

func NewRenderer(fsys fs.FS, loc *time.Location) (*Renderer, error) {
	funcs := templateFuncs(loc)
	assets, err := assetVersions(fsys)
	if err != nil {
		return nil, err
	}
	// asset "tailwind.css" → /static/tailwind.css?v=<хеш>: после обновления файла браузер
	// сразу берёт новую версию, а неизменённые файлы спокойно кэшируются.
	funcs["asset"] = func(name string) (string, error) {
		v, ok := assets[name]
		if !ok {
			return "", fmt.Errorf("нет файла static/%s", name)
		}
		return "/static/" + name + "?v=" + v, nil
	}
	base, err := template.New("").Funcs(funcs).ParseFS(fsys, "templates/layout.html", "templates/partials/*.html")
	if err != nil {
		return nil, fmt.Errorf("layout: %w", err)
	}

	rd := &Renderer{pages: map[string]*template.Template{}, base: base}
	err = fs.WalkDir(fsys, "templates/pages", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".html" {
			return err
		}
		t, err := template.Must(base.Clone()).ParseFS(fsys, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		name := strings.TrimSuffix(strings.TrimPrefix(p, "templates/pages/"), ".html")
		rd.pages[name] = t
		return nil
	})
	return rd, err
}

// assetVersions — короткие хеши содержимого файлов из static/.
func assetVersions(fsys fs.FS) (map[string]string, error) {
	out := map[string]string{}
	err := fs.WalkDir(fsys, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[strings.TrimPrefix(p, "static/")] = hex.EncodeToString(sum[:4])
		return nil
	})
	return out, err
}

// page рендерит страницу целиком. Шаблон сначала пишется в буфер,
// чтобы при ошибке не отдать клиенту половину HTML.
func (h *Handlers) page(w http.ResponseWriter, r *http.Request, status int, name, title string, data map[string]any) {
	t, ok := h.r.pages[name]
	if !ok {
		h.serverError(w, r, fmt.Errorf("шаблон %q не найден", name))
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	p := Page{
		Title: title,
		User:  middleware.UserFrom(r.Context()),
		Flash: popFlash(w, r),
		Path:  r.URL.Path,
		Data:  data,
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", p); err != nil {
		h.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// fragment рендерит именованный шаблон из partials (ответ на HTMX-запрос).
func (h *Handlers) fragment(w http.ResponseWriter, r *http.Request, name string, data any) {
	var buf bytes.Buffer
	if err := h.r.base.ExecuteTemplate(&buf, name, data); err != nil {
		h.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (h *Handlers) serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("ошибка сервера", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "Внутренняя ошибка сервера. Попробуйте ещё раз чуть позже.", http.StatusInternalServerError)
}

func (h *Handlers) NotFound(w http.ResponseWriter, r *http.Request) {
	h.page(w, r, http.StatusNotFound, "error", "Страница не найдена", map[string]any{
		"Code": 404, "Message": "Такой страницы нет. Возможно, ссылка устарела.",
	})
}

func (h *Handlers) Forbidden(w http.ResponseWriter, r *http.Request) {
	h.page(w, r, http.StatusForbidden, "error", "Нет доступа", map[string]any{
		"Code": 403, "Message": "Этот раздел доступен только учителю.",
	})
}

// --- flash-сообщения: живут в cookie до следующего показа страницы ---

const flashCookie = "bmath_flash"

func setFlash(w http.ResponseWriter, kind, text string) {
	http.SetCookie(w, &http.Cookie{
		Name:     flashCookie,
		Value:    url.QueryEscape(kind + ":" + text),
		Path:     "/",
		MaxAge:   60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func popFlash(w http.ResponseWriter, r *http.Request) *Flash {
	c, err := r.Cookie(flashCookie)
	if err != nil {
		return nil
	}
	http.SetCookie(w, &http.Cookie{Name: flashCookie, Path: "/", MaxAge: -1})
	v, err := url.QueryUnescape(c.Value)
	if err != nil {
		return nil
	}
	kind, text, ok := strings.Cut(v, ":")
	if !ok || text == "" {
		return nil
	}
	return &Flash{Kind: kind, Text: text}
}

// --- функции для шаблонов ---

func templateFuncs(loc *time.Location) template.FuncMap {
	return template.FuncMap{
		// plural 5 "ученик" "ученика" "учеников" → «учеников»
		"plural": plural,
		"add":    func(a, b int) int { return a + b },
		// statusClass — цвет кружка задачи: серый / жёлтый / зелёный
		"statusClass": func(status string) string {
			switch status {
			case "solved":
				return "bg-emerald-500 border-emerald-500 text-white hover:bg-emerald-600"
			case "skipped":
				return "bg-amber-100 border-amber-300 text-amber-900 hover:bg-amber-200"
			}
			return "bg-slate-100 border-slate-300 text-slate-600 hover:bg-slate-200"
		},
		"statusName": func(status string) string {
			switch status {
			case "solved":
				return "решена"
			case "skipped":
				return "отложена"
			}
			return "не открыта"
		},
		"datetime": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "—"
			}
			lt := t.In(loc)
			now := time.Now().In(loc)
			switch {
			case sameDay(lt, now):
				return "сегодня, " + lt.Format("15:04")
			case sameDay(lt, now.AddDate(0, 0, -1)):
				return "вчера, " + lt.Format("15:04")
			}
			return lt.Format("02.01.2006")
		},
		// navItem — пункт меню с подсветкой текущего раздела
		"navItem": func(href, label, current string) map[string]any {
			active := current == href || strings.HasPrefix(current, href+"/")
			if href == "/" || href == "/admin" {
				active = strings.TrimSuffix(current, "/") == strings.TrimSuffix(href, "/")
			}
			return map[string]any{"Href": href, "Label": label, "Active": active}
		},
		// sortLink .Data.Query "coins" "desc" — ссылка на сортировку по столбцу:
		// повторный клик меняет направление; defDir — направление при первом клике.
		"sortLink": func(q url.Values, key, defDir string) string {
			next := url.Values{}
			for k, v := range q {
				next[k] = v
			}
			dir := defDir
			if q.Get("sort") == key {
				dir = "asc"
				if q.Get("dir") == "asc" {
					dir = "desc"
				}
			}
			next.Set("sort", key)
			next.Set("dir", dir)
			return "?" + next.Encode()
		},
		"sortArrow": func(q url.Values, key string) string {
			if q.Get("sort") != key {
				return ""
			}
			if q.Get("dir") == "desc" {
				return "↓"
			}
			return "↑"
		},
		// heatHue — оттенок для процента: 0% красный (0), 100% зелёный (130)
		"heatHue": func(p int) int { return max(0, min(100, p)) * 130 / 100 },
		"truncate": func(n int, s string) string {
			s = strings.Join(strings.Fields(s), " ")
			if r := []rune(s); len(r) > n {
				return string(r[:n-1]) + "…"
			}
			return s
		},
		"coinReason": func(t models.CoinTransaction) string {
			switch t.Reason {
			case models.CoinReasonTaskSolved:
				return "решена задача"
			case models.CoinReasonReset:
				return "сброс рейтинга"
			case models.CoinReasonManual:
				return "учитель: " + t.Comment
			}
			return t.Reason
		},
		"dayLabel": func(t time.Time) string {
			return [...]string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}[t.Weekday()] + " " + t.Format("02.01")
		},
		// barHeight — высота столбика графика в процентах (минимум 4%, чтобы ноль был виден)
		"barHeight": func(n, maxN int) int {
			if maxN == 0 || n == 0 {
				return 4
			}
			return max(8, n*100/maxN)
		},
		"avatarColor": avatarColor,
		// streak — серия ученика на сейчас: Days, Done (сегодня уже решал), Best (рекорд)
		"streak": func(u models.User) Streak {
			days, done := u.StreakOn(time.Now().In(loc))
			return Streak{Days: days, Done: done, Best: max(u.BestStreak, days)}
		},
		"list":         func(v ...any) []any { return v },
		"datetimeFull": func(t time.Time) string { return t.In(loc).Format("02.01.2006 15:04") },
		// dict "a" 1 "b" 2 — передать несколько значений во вложенный шаблон
		"dict": func(kv ...any) (map[string]any, error) {
			if len(kv)%2 != 0 {
				return nil, fmt.Errorf("dict: нечётное число аргументов")
			}
			m := make(map[string]any, len(kv)/2)
			for i := 0; i < len(kv); i += 2 {
				k, ok := kv[i].(string)
				if !ok {
					return nil, fmt.Errorf("dict: ключ %v не строка", kv[i])
				}
				m[k] = kv[i+1]
			}
			return m, nil
		},
	}
}

func sameDay(a, b time.Time) bool {
	ya, ma, da := a.Date()
	yb, mb, db := b.Date()
	return ya == yb && ma == mb && da == db
}

func plural(n int, one, few, many string) string {
	n %= 100
	if n >= 11 && n <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

// Цвета кружков с инициалами (если аватар не загружен). Классы перечислены здесь целиком,
// чтобы Tailwind их нашёл при сборке CSS.
var avatarPalette = []string{
	"bg-indigo-100 text-indigo-700",
	"bg-emerald-100 text-emerald-700",
	"bg-amber-100 text-amber-800",
	"bg-rose-100 text-rose-700",
	"bg-sky-100 text-sky-700",
	"bg-violet-100 text-violet-700",
	"bg-teal-100 text-teal-700",
	"bg-orange-100 text-orange-700",
}

// avatarColor — постоянный цвет для ученика: зависит только от его id.
func avatarColor(id bson.ObjectID) string {
	sum := 0
	for _, b := range id {
		sum += int(b)
	}
	return avatarPalette[sum%len(avatarPalette)]
}

// Streak — серия для шаблонов.
type Streak struct {
	Days int
	Done bool // сегодня задача уже решена
	Best int
}
