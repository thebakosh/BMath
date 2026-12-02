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
