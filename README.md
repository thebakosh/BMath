# BMath

Веб-приложение по школьной математике: ученики решают задачи и получают BCoin, учитель видит прогресс.

**Стек:** Go 1.25 · chi · MongoDB (mongo-go-driver v2) · html/template + HTMX + Tailwind (CDN) + KaTeX.

## Быстрый старт (Docker)

```bash
docker compose up --build
```

Откройте http://localhost:8080 и войдите как учитель: логин `admin`, пароль `admin123`
(меняются через `.env`, см. `.env.example`). Проверка состояния: http://localhost:8080/health.

### Если Docker Hub не отвечает (`TLS handshake timeout`)

При медленном или нестабильном интернете образы можно скачать через зеркало Google и переименовать:

```bash
docker pull mirror.gcr.io/library/mongo:7 && docker tag mirror.gcr.io/library/mongo:7 mongo:7
docker pull mirror.gcr.io/library/golang:1.25-alpine && docker tag mirror.gcr.io/library/golang:1.25-alpine golang:1.25-alpine
```

После этого `docker compose up --build` возьмёт их локально. Скачивание Go-модулей в Dockerfile само повторяется при обрывах.

## Разработка без Docker для приложения

```bash
cp .env.example .env          # при необходимости поправьте значения
docker compose up -d mongo    # только база
go run ./cmd/server
```

Тесты: `go test ./...`

## Переменные окружения

| Переменная | Назначение | По умолчанию |
|---|---|---|
| `MONGO_URI` | строка подключения к MongoDB | `mongodb://localhost:27017` |
| `MONGO_DB` | имя базы | `bmath` |
| `ADMIN_LOGIN` / `ADMIN_PASSWORD` | учитель, создаётся при первом запуске | `admin` / — |
| `SESSION_SECRET` | секрет для токенов сессий (обязателен при `COOKIE_SECURE=true`) | dev-значение |
| `SITE_URL` | адрес сайта на карточках доступа | из запроса |
| `COOKIE_SECURE` | `true` на HTTPS (Render) | `false` |
| `SEED_DEMO` | при пустой базе создать 3 демо-темы с задачами | `false` (в compose — `true`) |
| `PORT` | порт HTTP | `8080` |

## Структура

```
cmd/server/          точка входа
internal/config      переменные окружения (+ загрузка .env)
internal/db          подключение к Mongo, индексы
internal/models      User, Group, Session, Topic, Task
internal/repo        работа с коллекциями
internal/service     бизнес-логика: вход и сессии, ученики, группы, пароли, темы и задачи
internal/answer      нормализация и проверка ответов (числа, дроби, текст)
internal/handlers    HTTP-хендлеры и маршруты
internal/middleware  LoadUser, RequireAuth, RequireAdmin
internal/translit    кириллица (рус. + каз.) → латиница для логинов
web/templates        layout, партиалы, страницы (встраиваются в бинарник)
web/static           css, js, иконка
seed/                создание админа и демо-тем при старте
```

## Что сделано

- **Этап 0** — каркас проекта, docker-compose с MongoDB, `/health`, базовый layout (Tailwind, HTMX, KaTeX), интерфейс на русском.
- **Этап 1** — вход/выход по логину и паролю, серверные сессии с TTL, `RequireAuth`/`RequireAdmin`,
  CRUD групп, добавление учеников по одному и списком (автологин транслитом, автопароль),
  карточки доступа для печати, предложение сменить пароль при первом входе, сброс пароля учителем.
- **Этап 2** — темы и задачи: CRUD в админке, классы, порядок, черновики, условие с LaTeX
  и живым превью (KaTeX в браузере), несколько правильных ответов, проверка числовых ответов
  при сохранении, демо-темы (`SEED_DEMO`). Пакет `answer` с нормализацией и сравнением ответов уже готов для этапа 3.

### Заметки по безопасности
- Пароли — bcrypt; в открытом виде пароль показывается только на карточке сразу после создания/сброса
  (держится в памяти сервера 2 часа, в базу не пишется).
- В коллекции `sessions` хранится не сам токен, а HMAC от него.
- CSRF: `http.CrossOriginProtection` из стандартной библиотеки (POST с чужих сайтов отклоняются).
- Подбор паролей: не больше 10 неудачных входов за 15 минут для пары «IP + логин».
