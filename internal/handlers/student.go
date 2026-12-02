package handlers

import (
	"errors"
	"net/http"

	"bmath/internal/middleware"
	"bmath/internal/repo"
)

func (h *Handlers) Home(w http.ResponseWriter, r *http.Request) {
	u := middleware.UserFrom(r.Context())
	if u.IsAdmin() {
		redirect(w, r, "/admin")
		return
	}
	h.page(w, r, http.StatusOK, "student/home", "Главная", nil)
}

// ComingSoon — заглушка для разделов следующих этапов.
func (h *Handlers) ComingSoon(title string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.page(w, r, http.StatusOK, "student/soon", title, nil)
	}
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
