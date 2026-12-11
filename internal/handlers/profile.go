package handlers

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"bmath/internal/avatar"
	"bmath/internal/middleware"
	"bmath/internal/repo"
)

// NicknameSubmit — ученик меняет (или убирает пустым полем) свой никнейм.
func (h *Handlers) NicknameSubmit(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	nick, err := h.profile.SetNickname(r.Context(), u.ID, r.PostFormValue("nickname"))
	if msg, isUser := userMessage(err); isUser {
		setFlash(w, "err", msg)
		redirect(w, r, "/profile#nickname")
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	if nick == "" {
		setFlash(w, "ok", "Никнейм убран — в рейтинге видно только имя и фамилию")
	} else {
		setFlash(w, "ok", "Никнейм сохранён")
	}
	redirect(w, r, "/profile")
}

// AvatarUpload принимает картинку из формы (поле avatar).
// С ?js=1 (загрузка через fetch из app.js) отвечает 204 или 422 с текстом ошибки вместо редиректа.
func (h *Handlers) AvatarUpload(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	js := r.URL.Query().Get("js") == "1"
	fail := func(msg string) {
		if js {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, msg)
			return
		}
		setFlash(w, "err", msg)
		redirect(w, r, "/profile")
	}

	r.Body = http.MaxBytesReader(w, r.Body, avatar.MaxUploadBytes+64<<10) // + место на заголовки multipart
	file, _, err := r.FormFile("avatar")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail("Файл больше 8 МБ — выбери картинку поменьше")
			return
		}
		fail("Выбери картинку")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, avatar.MaxUploadBytes+1))
	if err != nil {
		fail("Не удалось прочитать файл — попробуй ещё раз")
		return
	}

	err = h.profile.SetAvatar(r.Context(), u.ID, data)
	if msg, isUser := userMessage(err); isUser {
		fail(msg)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Аватар обновлён")
	if js {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	redirect(w, r, "/profile")
}

func (h *Handlers) AvatarDelete(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	if err := h.profile.DeleteAvatar(r.Context(), u.ID); err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Аватар удалён")
	redirect(w, r, "/profile")
}

// AvatarImage отдаёт картинку аватара. Только для вошедших: фото детей не должны быть публичными.
func (h *Handlers) AvatarImage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	a, err := h.profile.Avatar(r.Context(), id)
	if errors.Is(err, repo.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "image/jpeg")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if r.URL.Query().Has("v") { // версия меняется при каждой загрузке — можно кэшировать надолго
		hd.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		hd.Set("Cache-Control", "private, no-cache")
	}
	http.ServeContent(w, r, "", a.UpdatedAt, bytes.NewReader(a.Data))
}

// --- модерация учителем ---

func (h *Handlers) AdminStudentAvatarDelete(w http.ResponseWriter, r *http.Request) {
	u, ok := h.studentFromURL(w, r)
	if !ok {
		return
	}
	if err := h.profile.DeleteAvatar(r.Context(), u.ID); err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Аватар ученика удалён")
	redirect(w, r, studentURL(u))
}

func (h *Handlers) AdminStudentNicknameReset(w http.ResponseWriter, r *http.Request) {
	u, ok := h.studentFromURL(w, r)
	if !ok {
		return
	}
	if _, err := h.profile.SetNickname(r.Context(), u.ID, ""); err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Никнейм ученика убран")
	redirect(w, r, studentURL(u))
}
