// Package handlers — HTTP-хендлеры и маршруты.
package handlers

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/backup"
	"bmath/internal/config"
	"bmath/internal/middleware"
	"bmath/internal/repo"
	"bmath/internal/service"
)

type Deps struct {
	Config   *config.Config
	Renderer *Renderer
	Static   fs.FS // содержимое web/static
	Ping     func(context.Context) error
	Auth     *service.Auth
	Students *service.Students
	Groups   *service.Groups
	Content  *service.Content
	Solve    *service.Solve
	Progress *service.Progress
	Ranking  *service.Ranking
	Profile  *service.Profile
	Users    *repo.Users
	Export   func(context.Context, io.Writer) error // бэкап всей базы в JSON
	Backups  *backup.Auto                           // автобэкапы
	Location *time.Location                         // часовой пояс для «сегодня» на дашборде
}

type Handlers struct {
	cfg      *config.Config
	r        *Renderer
	static   fs.FS
	ping     func(context.Context) error
	auth     *service.Auth
	students *service.Students
	groups   *service.Groups
	content  *service.Content
	solve    *service.Solve
	progress *service.Progress
	ranking  *service.Ranking
	profile  *service.Profile
	users    *repo.Users
	export   func(context.Context, io.Writer) error
	backups  *backup.Auto
	loc      *time.Location
	creds    *service.CredStore
	guard    *service.LoginGuard
}

func New(d Deps) *Handlers {
	return &Handlers{
		cfg:      d.Config,
		r:        d.Renderer,
		static:   d.Static,
		ping:     d.Ping,
		auth:     d.Auth,
		students: d.Students,
		groups:   d.Groups,
		content:  d.Content,
		solve:    d.Solve,
		progress: d.Progress,
		ranking:  d.Ranking,
		profile:  d.Profile,
		users:    d.Users,
		export:   d.Export,
		backups:  d.Backups,
		loc:      d.Location,
		creds:    service.NewCredStore(2 * time.Hour),
		guard:    service.NewLoginGuard(10, 15*time.Minute),
	}
}

// Routes собирает роутер приложения.
func (h *Handlers) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RealIP, chimw.Logger, chimw.Recoverer)

	r.Get("/health", h.Health)
	r.Handle("/static/*", http.StripPrefix("/static/", staticHandler(h.static)))

	r.Group(func(r chi.Router) {
		r.Use(middleware.LoadUser(h.auth, h.cfg.CookieSecure))

		r.Get("/login", h.LoginPage)
		r.Post("/login", h.Login)
		r.Post("/logout", h.Logout)

		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireAuth)

			// ученик (админ тоже может открыть профиль и сменить пароль)
			r.Get("/", h.Home)
			r.Get("/topics", h.Topics)
			r.Get("/topics/{id}", h.TopicStart)
			r.Get("/topics/{id}/tasks/{n}", h.TaskPage)
			r.Post("/tasks/{id}/answer", h.Answer)
			r.Get("/progress", h.ProgressPage)
			r.Get("/leaderboard", h.Leaderboard)
			r.Get("/profile", h.Profile)
			r.Get("/profile/password", h.PasswordPage)
			r.Post("/profile/password", h.PasswordSubmit)
			r.Post("/profile/password/skip", h.PasswordSkip)
			r.Post("/profile/nickname", h.NicknameSubmit)
			r.Post("/profile/avatar", h.AvatarUpload)
			r.Post("/profile/avatar/delete", h.AvatarDelete)
			r.Get("/avatars/{id}", h.AvatarImage)

			r.Route("/admin", func(r chi.Router) {
				r.Use(middleware.RequireAdmin(h.Forbidden))

				r.Get("/", h.AdminDashboard)

				r.Get("/groups", h.AdminGroups)
				r.Post("/groups", h.AdminGroupCreate)
				r.Post("/groups/{id}/rename", h.AdminGroupRename)
				r.Post("/groups/{id}/delete", h.AdminGroupDelete)

				r.Get("/students", h.AdminStudents)
				r.Get("/students/new", h.AdminStudentNewPage)
				r.Post("/students/new", h.AdminStudentNew)
				r.Get("/students/bulk", h.AdminStudentsBulkPage)
				r.Post("/students/bulk", h.AdminStudentsBulk)
				r.Get("/students/cards", h.AdminCards)
				r.Get("/students/suggest-login", h.AdminSuggestLogin)
				r.Get("/students/{id}", h.AdminStudent)
				r.Post("/students/{id}", h.AdminStudentUpdate)
				r.Post("/students/{id}/password", h.AdminResetPassword)
				r.Post("/students/{id}/coins", h.AdminStudentCoins)
				r.Post("/students/{id}/block", h.AdminStudentBlock)
				r.Post("/students/{id}/delete", h.AdminStudentDelete)
				r.Post("/students/{id}/avatar/delete", h.AdminStudentAvatarDelete)
				r.Post("/students/{id}/nickname/reset", h.AdminStudentNicknameReset)

				r.Get("/progress", h.AdminProgress)
				r.Get("/leaderboard", h.AdminLeaderboard)
				r.Post("/leaderboard/reset", h.AdminLeaderboardReset)

				r.Get("/topics", h.AdminTopics)
				r.Get("/topics/new", h.AdminTopicNewPage)
				r.Post("/topics/new", h.AdminTopicCreate)
				r.Get("/topics/{id}", h.AdminTopic)
				r.Post("/topics/{id}", h.AdminTopicUpdate)
				r.Post("/topics/{id}/delete", h.AdminTopicDelete)
				r.Get("/topics/{id}/tasks/new", h.AdminTaskNewPage)
				r.Post("/topics/{id}/tasks/new", h.AdminTaskCreate)
				r.Get("/topics/{id}/tasks/{taskID}", h.AdminTaskEditPage)
				r.Post("/topics/{id}/tasks/{taskID}", h.AdminTaskUpdate)
				r.Post("/topics/{id}/tasks/{taskID}/delete", h.AdminTaskDelete)
				r.Post("/topics/{id}/tasks/{taskID}/move", h.AdminTaskMove)

				r.Get("/import", h.AdminImportPage)
				r.Post("/import", h.AdminImport)
				r.Get("/export", h.AdminExport)
				r.Get("/backups", h.AdminBackups)
				r.Post("/backups", h.AdminBackupNow)
				r.Get("/backups/{id}", h.AdminBackupDownload)
			})
		})

		r.NotFound(h.NotFound)
	})

	// Защита от CSRF средствами стандартной библиотеки (Go 1.25+):
	// POST с чужого сайта отклоняется по заголовкам Sec-Fetch-Site / Origin.
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Запрос отклонён: отправка формы с другого сайта", http.StatusForbidden)
	}))
	return cop.Handler(r)
}

func staticHandler(fsys fs.FS) http.Handler {
	files := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") || r.URL.Path == "" { // без листинга папок
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Has("v") { // ссылка с хешем содержимого (template func asset) — можно кэшировать надолго
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		files.ServeHTTP(w, r)
	})
}

// Health — проверка для Render и docker: сервер жив и база отвечает.
func (h *Handlers) Health(w http.ResponseWriter, r *http.Request) {
	status, mongo, code := "ok", "ok", http.StatusOK
	if err := h.ping(r.Context()); err != nil {
		status, mongo, code = "degraded", "error: "+err.Error(), http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status, "mongo": mongo})
}

// --- мелкие помощники ---

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func parseID(s string) (bson.ObjectID, bool) {
	id, err := bson.ObjectIDFromHex(s)
	return id, err == nil
}

// clientIP — IP клиента (chi RealIP уже подставил X-Forwarded-For от прокси Render).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// siteURL — адрес сайта для карточек доступа.
func (h *Handlers) siteURL(r *http.Request) string {
	if h.cfg.SiteURL != "" {
		return h.cfg.SiteURL
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// safeNext разрешает редирект только на локальные пути (защита от open redirect).
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return ""
	}
	return next
}
