// Package config читает настройки приложения из переменных окружения.
package config

import (
	"bufio"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port          string // порт HTTP-сервера (Render передаёт PORT сам)
	MongoURI      string
	MongoDB       string // имя базы
	AdminLogin    string // логин админа, создаваемого при первом запуске
	AdminPassword string
	SessionSecret string // секрет для хеширования токенов сессий
	SiteURL       string // адрес сайта для карточек доступа (если пусто — берётся из запроса)
	CookieSecure  bool   // ставить cookie только по HTTPS (на Render — true)
	SeedDemo      bool   // при пустой базе создать демо-темы с задачами

	// Автобэкап: раз в сутки копия базы сохраняется в MongoDB (последние BackupKeep штук)
	// и, если настроена почта, уходит письмом на BackupEmail.
	BackupAuto  bool
	BackupKeep  int
	BackupEmail []string // получатели, через запятую
	SMTP        SMTP
}

// SMTP — почта для отправки бэкапов. Пустой Host — почта не настроена.
type SMTP struct {
	Host     string
	Port     int // 587 (STARTTLS) или 465 (TLS)
	User     string
	Password string
	From     string // по умолчанию — User
}

const devSessionSecret = "dev-insecure-secret-change-me"

// Load загружает .env (если есть) и читает переменные окружения.
func Load() (*Config, error) {
	loadDotEnv(".env")

	cfg := &Config{
		Port:          getenv("PORT", "8080"),
		MongoURI:      getenv("MONGO_URI", "mongodb://localhost:27017"),
		MongoDB:       getenv("MONGO_DB", "bmath"),
		AdminLogin:    strings.ToLower(strings.TrimSpace(getenv("ADMIN_LOGIN", "admin"))),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
		SessionSecret: os.Getenv("SESSION_SECRET"),
		SiteURL:       strings.TrimRight(os.Getenv("SITE_URL"), "/"),
		CookieSecure:  getbool("COOKIE_SECURE", false),
		SeedDemo:      getbool("SEED_DEMO", false),
		BackupAuto:    getbool("BACKUP_AUTO", true),
		BackupKeep:    getint("BACKUP_KEEP", 7),
		BackupEmail:   splitList(os.Getenv("BACKUP_EMAIL")),
		SMTP: SMTP{
			Host:     strings.TrimSpace(os.Getenv("SMTP_HOST")),
			Port:     getint("SMTP_PORT", 587),
			User:     strings.TrimSpace(os.Getenv("SMTP_USER")),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     strings.TrimSpace(os.Getenv("SMTP_FROM")),
		},
	}
	if cfg.SMTP.From == "" {
		cfg.SMTP.From = cfg.SMTP.User
	}
	if cfg.BackupKeep < 1 {
		cfg.BackupKeep = 1
	}
	if cfg.SMTP.Host != "" && len(cfg.BackupEmail) == 0 {
		slog.Warn("SMTP_HOST задан, но BACKUP_EMAIL пуст — бэкапы на почту отправляться не будут")
	}

	if cfg.SessionSecret == "" {
		if cfg.CookieSecure {
			return nil, errors.New("SESSION_SECRET обязателен в продакшене (COOKIE_SECURE=true)")
		}
		slog.Warn("SESSION_SECRET не задан — используется небезопасное значение для разработки")
		cfg.SessionSecret = devSessionSecret
	}
	return cfg, nil
}

func getenv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getint(key string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil {
		return def
	}
	return v
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func getbool(key string, def bool) bool {
	v, err := strconv.ParseBool(os.Getenv(key))
	if err != nil {
		return def
	}
	return v
}

// loadDotEnv — минимальный загрузчик .env: KEY=VALUE построчно, # — комментарий.
// Уже заданные переменные окружения не перезаписываются.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(strings.TrimPrefix(key, "export "))
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, val)
		}
	}
}
