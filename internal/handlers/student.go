package handlers

import (
	"errors"
	"net/http"

	"bmath/internal/middleware"
	"bmath/internal/repo"
	"bmath/internal/service"
)

// Home — главная ученика: баланс, место, «Продолжить», отложенные задачи, лидерборд.
func (h *Handlers) Home(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	if u.IsAdmin() {
		redirect(w, r, "/admin")
		return
	}
	home, err := h.progress.Home(r.Context(), u.ID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	groupPlace, allPlace, err := h.ranking.Places(r.Context(), u)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	board, err := h.ranking.ForStudent(r.Context(), u, r.URL.Query().Get("scope"))
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "student/home", "Главная", map[string]any{
		"Home": home, "GroupPlace": groupPlace, "AllPlace": allPlace, "Board": board,
	})
}

// Leaderboard — рейтинг: вкладки «Моя группа» / «Общий». Для HTMX — только фрагмент таблицы.
func (h *Handlers) Leaderboard(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	if u.IsAdmin() {
		redirect(w, r, "/admin/leaderboard")
		return
	}
	board, err := h.ranking.ForStudent(r.Context(), u, r.URL.Query().Get("scope"))
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		h.fragment(w, r, "leaderboard", board)
		return
	}
	h.page(w, r, http.StatusOK, "student/leaderboard", "Рейтинг", map[string]any{"Board": board})
}

// ProgressPage — «Мой прогресс»: итоги, места в рейтинге, таблица по темам.
func (h *Handlers) ProgressPage(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	if u.IsAdmin() {
		redirect(w, r, "/admin/progress")
		return
	}
	topics, err := h.progress.StudentTopics(r.Context(), u.ID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	groupPlace, allPlace, err := h.ranking.Places(r.Context(), u)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "student/progress", "Прогресс", map[string]any{
		"Summary": service.Summarize(topics), "ByGrade": service.ByGrade(topics),
		"GroupPlace": groupPlace, "AllPlace": allPlace,
	})
}

func (h *Handlers) Profile(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	groupName := ""
	if u.GroupID != nil {
		g, err := h.groups.ByID(r.Context(), *u.GroupID)
		if err != nil && !errors.Is(err, repo.ErrNotFound) {
			h.serverError(w, r, err)
			return
		}
		if g != nil {
			groupName = g.Name
		}
	}
	h.page(w, r, http.StatusOK, "student/profile", "Профиль", map[string]any{"GroupName": groupName})
}
