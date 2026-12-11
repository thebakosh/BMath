package handlers

import (
	"bytes"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"bmath/internal/backup"
)

// AdminBackups — список автобэкапов, кнопка «Сделать сейчас», состояние почты.
func (h *Handlers) AdminBackups(w http.ResponseWriter, r *http.Request) {
	list, err := h.backups.List(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "admin/backups", "Бэкапы", map[string]any{
		"Backups": list, "MailTo": strings.Join(h.backups.MailTo(), ", "), "Keep": h.backups.Keep(),
	})
}

// AdminBackupNow делает бэкап по кнопке (и заодно проверяет, что почта настроена правильно).
func (h *Handlers) AdminBackupNow(w http.ResponseWriter, r *http.Request) {
	st, err := h.backups.Make(r.Context(), backup.KindManual)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	switch {
	case st.EmailError != "":
		setFlash(w, "err", "Бэкап сохранён, но письмо не ушло: "+st.EmailError)
	case st.Emailed:
		setFlash(w, "ok", "Бэкап сделан и отправлен на почту ("+st.HumanSize()+")")
	default:
		setFlash(w, "ok", "Бэкап сделан ("+st.HumanSize()+")")
	}
	redirect(w, r, "/admin/backups")
}

// AdminBackupDownload отдаёт сохранённый бэкап файлом .json.gz.
func (h *Handlers) AdminBackupDownload(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return
	}
	st, err := h.backups.Get(r.Context(), id)
	if errors.Is(err, mongo.ErrNoDocuments) || (err == nil && !st.InDB) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+h.backups.FileName(st.CreatedAt)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", st.CreatedAt, bytes.NewReader(st.Data))
}
