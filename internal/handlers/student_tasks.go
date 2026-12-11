package handlers

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"bmath/internal/middleware"
	"bmath/internal/service"
)

// Topics — список опубликованных тем по классам с прогрессом ученика.
func (h *Handlers) Topics(w http.ResponseWriter, r *http.Request) {
	topics, err := h.progress.StudentTopics(r.Context(), middleware.UserFrom(r.Context()).ID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "student/topics", "Задачи", map[string]any{"ByGrade": service.ByGrade(topics)})
}

// TopicStart открывает первую нерешённую задачу темы.
func (h *Handlers) TopicStart(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return
	}
	n, err := h.solve.FirstUnsolved(r.Context(), middleware.UserFrom(r.Context()), id)
	if service.IsNotFound(err) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/topics/%s/tasks/%d", id.Hex(), n))
}

// TaskPage — задача №n темы (любая, порядок решения свободный).
func (h *Handlers) TaskPage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(chi.URLParam(r, "id"))
	n, err := strconv.Atoi(chi.URLParam(r, "n"))
	if !ok || err != nil {
		h.NotFound(w, r)
		return
	}
	v, err := h.solve.OpenTask(r.Context(), middleware.UserFrom(r.Context()), id, n)
	if service.IsNotFound(err) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "student/task", v.Topic.Title, map[string]any{"View": v})
}

// Answer проверяет ответ. Для HTMX возвращает фрагмент с результатом и
// out-of-band обновлениями (баланс, кружок задачи, прогресс темы).
// Без JS — редирект обратно на задачу с flash-сообщением.
func (h *Handlers) Answer(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return
	}
	u := middleware.UserFrom(r.Context())
	res, err := h.solve.Submit(r.Context(), u, taskID, r.PostFormValue("answer"))
	if service.IsNotFound(err) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Cache-Control", "no-store")
		h.fragment(w, r, "answer_result", res)
		return
	}
	kind, text := "err", resultText(res)
	if res.Correct {
		kind = "ok"
	}
	setFlash(w, kind, text)
	redirect(w, r, fmt.Sprintf("/topics/%s/tasks/%d", res.View.Topic.ID.Hex(), res.Item.N))
}

// resultText — текст результата для режима без JS.
func resultText(res *service.AnswerResult) string {
	switch {
	case res.Empty:
		return "Введи ответ"
	case res.NotNumber:
		return "Ответ должен быть числом: например 12, -3, 0,75 или 3/4 — без единиц измерения"
	case res.TooFast:
		return "Не так быстро — подожди пару секунд"
	case res.Correct && res.FirstSolve && res.StreakUp:
		return fmt.Sprintf("Верно! +1 BCoin. Серия: %d %s подряд 🔥", res.Streak, plural(res.Streak, "день", "дня", "дней"))
	case res.Correct && res.FirstSolve:
		return "Верно! +1 BCoin"
	case res.Correct:
		return "Верно!"
	}
	return "Неверно, попробуй ещё раз"
}
