package handlers

import (
	"errors"
	"net/http"

	"bmath/internal/middleware"
	"bmath/internal/models"
	"bmath/internal/service"
)

func (h *Handlers) LoginPage(w http.ResponseWriter, r *http.Request) {
	if u := middleware.UserFrom(r.Context()); u != nil {
		redirect(w, r, homeFor(u))
		return
	}
	h.page(w, r, http.StatusOK, "auth/login", "Вход", map[string]any{
		"Next": safeNext(r.URL.Query().Get("next")),
	})
}

func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	login := service.NormalizeLogin(r.PostFormValue("login"))
	password := r.PostFormValue("password")
	next := safeNext(r.PostFormValue("next"))

	fail := func(status int, msg string) {
		h.page(w, r, status, "auth/login", "Вход", map[string]any{
			"Next": next, "Login": login, "Error": msg,
		})
	}

	if login == "" || password == "" {
		fail(http.StatusUnprocessableEntity, "Введите логин и пароль")
		return
	}

	guardKey := clientIP(r) + "|" + login
	if !h.guard.Allowed(guardKey) {
		fail(http.StatusTooManyRequests, "Слишком много неудачных попыток. Подождите 15 минут или обратитесь к учителю.")
		return
	}

	u, token, err := h.auth.Login(r.Context(), login, password)
	switch {
	case errors.Is(err, service.ErrInvalidCredentials):
		h.guard.Fail(guardKey)
		fail(http.StatusUnauthorized, "Неверный логин или пароль")
		return
	case errors.Is(err, service.ErrBlocked):
		fail(http.StatusForbidden, err.Error())
		return
	case err != nil:
		h.serverError(w, r, err)
		return
	}
	h.guard.Reset(guardKey)
	middleware.SetSessionCookie(w, token, h.cfg.CookieSecure)

	switch {
	case u.MustChangePassword:
		redirect(w, r, "/profile/password")
	case next != "":
		redirect(w, r, next)
	default:
		redirect(w, r, homeFor(u))
	}
}

func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(middleware.SessionCookie); err == nil {
		_ = h.auth.Logout(r.Context(), c.Value)
	}
	middleware.ClearSessionCookie(w, h.cfg.CookieSecure)
	redirect(w, r, "/login")
}

func homeFor(u *models.User) string {
	if u.IsAdmin() {
		return "/admin"
	}
	return "/"
}

// --- смена пароля (ученик и админ) ---

func (h *Handlers) PasswordPage(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	h.page(w, r, http.StatusOK, "student/password", "Смена пароля", map[string]any{
		"First": u.MustChangePassword,
	})
}

func (h *Handlers) PasswordSubmit(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	current := r.PostFormValue("current")
	newPass := r.PostFormValue("new")
	confirm := r.PostFormValue("confirm")

	fail := func(msg string) {
		h.page(w, r, http.StatusUnprocessableEntity, "student/password", "Смена пароля", map[string]any{
			"First": u.MustChangePassword, "Error": msg,
		})
	}
	if newPass != confirm {
		fail("Новый пароль и повтор не совпадают")
		return
	}
	err := h.auth.ChangePassword(r.Context(), u, middleware.TokenFrom(r.Context()), current, newPass)
	switch {
	case errors.Is(err, service.ErrWrongPassword),
		errors.Is(err, service.ErrPasswordTooShort),
		errors.Is(err, service.ErrPasswordTooLong):
		fail(err.Error())
		return
	case err != nil:
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Пароль изменён. Запомни его!")
	redirect(w, r, homeFor(u))
}

func (h *Handlers) PasswordSkip(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	if err := h.auth.SkipPasswordChange(r.Context(), u); err != nil {
		h.serverError(w, r, err)
		return
	}
	redirect(w, r, homeFor(u))
}
