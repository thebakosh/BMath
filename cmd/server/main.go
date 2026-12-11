package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // часовые пояса внутри бинарника (в distroless-образе их нет)

	"bmath/internal/backup"
	"bmath/internal/config"
	"bmath/internal/db"
	"bmath/internal/handlers"
	"bmath/internal/repo"
	"bmath/internal/service"
	"bmath/seed"
	"bmath/web"
)

// Часовой пояс для отображения дат (Казахстан).
const timezone = "Asia/Almaty"

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("сервер остановлен с ошибкой", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	client, database, err := db.Connect(ctx, cfg.MongoURI, cfg.MongoDB)
	if err != nil {
		return err
	}
	defer client.Disconnect(context.Background())
	slog.Info("MongoDB подключена", "db", cfg.MongoDB)

	if err := db.EnsureIndexes(ctx, database); err != nil {
		return err
	}

	users := repo.NewUsers(database)
	groups := repo.NewGroups(database)
	sessions := repo.NewSessions(database)

	auth := service.NewAuth(users, sessions, cfg.SessionSecret)
	topics := repo.NewTopics(database)
	tasks := repo.NewTasks(database)
	progress := repo.NewProgress(database)
	content := service.NewContent(topics, tasks, progress)
	if err := seed.Run(ctx, cfg, auth, content); err != nil {
		return err
	}

	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return err
	}
	renderer, err := handlers.NewRenderer(web.FS, loc)
	if err != nil {
		return err
	}
	static, err := fs.Sub(web.FS, "static")
	if err != nil {
		return err
	}

	backups := backup.NewAuto(database, cfg, loc)
	if cfg.BackupAuto {
		go backups.Run(ctx)
		slog.Info("автобэкап включён", "keep", cfg.BackupKeep, "email", len(backups.MailTo()) > 0)
	}

	h := handlers.New(handlers.Deps{
		Config:   cfg,
		Renderer: renderer,
		Static:   static,
		Ping:     func(ctx context.Context) error { return db.Ping(ctx, client) },
		Auth:     auth,
		Students: service.NewStudents(users, groups, sessions, progress),
		Groups:   service.NewGroups(groups, users),
		Content:  content,
		Solve:    service.NewSolve(topics, tasks, progress, users, loc),
		Progress: service.NewProgress(topics, tasks, progress, users, groups),
		Ranking:  service.NewRanking(users, groups, progress),
		Profile:  service.NewProfile(users),
		Users:    users,
		Export:   func(ctx context.Context, w io.Writer) error { return backup.Export(ctx, database, w) },
		Location: loc,
		Backups:  backups,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           h.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("сервер запущен", "addr", "http://localhost:"+cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	slog.Info("остановка сервера…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
