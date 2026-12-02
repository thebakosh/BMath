package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"bmath/internal/models"
	"bmath/internal/repo"
)

const SessionTTL = 30 * 24 * time.Hour

var (
	ErrInvalidCredentials = UserError("неверный логин или пароль")
	ErrBlocked            = UserError("аккаунт заблокирован — обратитесь к учителю")
	ErrWrongPassword      = UserError("текущий пароль введён неверно")
)

// Хеш для выравнивания времени ответа, когда логина не существует.
var dummyHash, _ = HashPassword("dummy-password")

type Auth struct {
	users    *repo.Users
	sessions *repo.Sessions
	secret   []byte
}

func NewAuth(users *repo.Users, sessions *repo.Sessions, secret string) *Auth {
	return &Auth{users: users, sessions: sessions, secret: []byte(secret)}
}

// NormalizeLogin приводит логин к виду, в котором он хранится.
func NormalizeLogin(login string) string {
	return strings.ToLower(strings.TrimSpace(login))
}

// Login проверяет логин и пароль и создаёт сессию. Возвращает токен для cookie.
func (a *Auth) Login(ctx context.Context, login, password string) (*models.User, string, error) {
	u, err := a.users.ByLogin(ctx, NormalizeLogin(login))
	if errors.Is(err, repo.ErrNotFound) {
		CheckPassword(dummyHash, password)
		return nil, "", ErrInvalidCredentials
	}
	if err != nil {
		return nil, "", err
	}
	if !CheckPassword(u.PasswordHash, password) {
		return nil, "", ErrInvalidCredentials
	}
	if u.Blocked {
		return nil, "", ErrBlocked
	}
	token, err := a.newSession(ctx, u)
	if err != nil {
		return nil, "", err
	}
	return u, token, nil
}

func (a *Auth) newSession(ctx context.Context, u *models.User) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := time.Now().UTC()
	s := &models.Session{
		ID:        a.sessionID(token),
		UserID:    u.ID,
		ExpiresAt: now.Add(SessionTTL),
		CreatedAt: now,
	}
	if err := a.sessions.Create(ctx, s); err != nil {
		return "", err
	}
	return token, nil
}

// sessionID — то, что хранится в базе: HMAC-SHA256 от токена.
func (a *Auth) sessionID(token string) string {
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(token))
	return hex.EncodeToString(m.Sum(nil))
}

// UserByToken возвращает пользователя по токену из cookie.
// Для заблокированных и удалённых пользователей сессия удаляется.
func (a *Auth) UserByToken(ctx context.Context, token string) (*models.User, error) {
	if token == "" {
		return nil, repo.ErrNotFound
	}
	id := a.sessionID(token)
	s, err := a.sessions.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	u, err := a.users.ByID(ctx, s.UserID)
	if errors.Is(err, repo.ErrNotFound) || (err == nil && u.Blocked) {
		_ = a.sessions.Delete(ctx, id)
		return nil, repo.ErrNotFound
	}
	return u, err
}

func (a *Auth) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return a.sessions.Delete(ctx, a.sessionID(token))
}

// ChangePassword меняет пароль пользователя и завершает его остальные сессии
// (текущая, по currentToken, остаётся).
func (a *Auth) ChangePassword(ctx context.Context, u *models.User, currentToken, oldPass, newPass string) error {
	if !CheckPassword(u.PasswordHash, oldPass) {
		return ErrWrongPassword
	}
	if err := ValidatePassword(newPass); err != nil {
		return err
	}
	hash, err := HashPassword(newPass)
	if err != nil {
		return err
	}
	if err := a.users.SetPassword(ctx, u.ID, hash, false); err != nil {
		return err
	}
	return a.sessions.DeleteByUser(ctx, u.ID, a.sessionID(currentToken))
}

// SkipPasswordChange — ученик отказался менять пароль при первом входе.
func (a *Auth) SkipPasswordChange(ctx context.Context, u *models.User) error {
	return a.users.SetMustChangePassword(ctx, u.ID, false)
}

// TouchActive обновляет lastActiveAt не чаще раза в минуту, чтобы не писать в базу на каждый запрос.
func (a *Auth) TouchActive(ctx context.Context, u *models.User) {
	now := time.Now().UTC()
	if u.LastActiveAt != nil && now.Sub(*u.LastActiveAt) < time.Minute {
		return
	}
	_ = a.users.TouchActive(ctx, u.ID, now)
}

// EnsureAdmin создаёт админа при первом запуске. Если пользователь с таким логином
// уже есть, ничего не меняет (пароль из env не перезаписывает сменённый).
func (a *Auth) EnsureAdmin(ctx context.Context, login, password string) (created bool, err error) {
	login = NormalizeLogin(login)
	if login == "" || password == "" {
		return false, UserError("ADMIN_LOGIN и ADMIN_PASSWORD должны быть заданы")
	}
	exists, err := a.users.LoginExists(ctx, login)
	if err != nil || exists {
		return false, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	err = a.users.Create(ctx, &models.User{
		FirstName:    "Учитель",
		Login:        login,
		PasswordHash: hash,
		Role:         models.RoleAdmin,
	})
	if errors.Is(err, repo.ErrDuplicate) { // гонка двух инстансов — не страшно
		return false, nil
	}
	return err == nil, err
}
