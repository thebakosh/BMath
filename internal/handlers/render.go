package handlers

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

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
