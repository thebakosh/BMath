package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"bmath/internal/models"
	"bmath/internal/repo"
	"bmath/internal/service"
)

func grades() []int {
	g := make([]int, 0, service.MaxGrade-service.MinGrade+1)
	for i := service.MinGrade; i <= service.MaxGrade; i++ {
		g = append(g, i)
	}
	return g
}

// formInt читает целое из формы; пустое поле — 0.
func formInt(r *http.Request, name string) (int, bool) {
	v := strings.TrimSpace(r.PostFormValue(name))
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

// --- темы ---

func (h *Handlers) AdminTopics(w http.ResponseWriter, r *http.Request) {
	groups, err := h.content.ListTopics(r.Context())
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	h.page(w, r, http.StatusOK, "admin/topics", "Темы и задачи", map[string]any{"ByGrade": groups})
}

func (h *Handlers) AdminTopicNewPage(w http.ResponseWriter, r *http.Request) {
	grade, _ := strconv.Atoi(r.URL.Query().Get("grade"))
	if grade < service.MinGrade || grade > service.MaxGrade {
		grade = service.MinGrade
	}
	h.page(w, r, http.StatusOK, "admin/topic_new", "Новая тема", map[string]any{
		"Grades": grades(),
		"Topic":  models.Topic{Grade: grade, Published: true},
	})
}

func topicInput(r *http.Request) (service.TopicInput, error) {
	in := service.TopicInput{
		Title:       r.PostFormValue("title"),
		Description: r.PostFormValue("description"),
		Published:   r.PostFormValue("published") == "on",
	}
	var ok bool
	if in.Grade, ok = formInt(r, "grade"); !ok {
		return in, service.ErrTopicGrade
	}
	if in.Order, ok = formInt(r, "order"); !ok {
		return in, service.ErrOrderInvalid
	}
	return in, nil
}

func topicFromInput(in service.TopicInput) models.Topic {
	return models.Topic{Title: in.Title, Description: in.Description, Grade: in.Grade, Order: in.Order, Published: in.Published}
}

func (h *Handlers) AdminTopicCreate(w http.ResponseWriter, r *http.Request) {
	in, err := topicInput(r)
	var t *models.Topic
	if err == nil {
		t, err = h.content.CreateTopic(r.Context(), in)
	}
	if msg, ok := userMessage(err); ok {
		h.page(w, r, http.StatusUnprocessableEntity, "admin/topic_new", "Новая тема", map[string]any{
			"Grades": grades(), "Topic": topicFromInput(in), "Error": msg,
		})
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", fmt.Sprintf("Тема «%s» создана. Теперь добавьте задачи.", t.Title))
	redirect(w, r, "/admin/topics/"+t.ID.Hex())
}

// loadTopic достаёт тему из URL; при ошибке сам отвечает клиенту.
func (h *Handlers) loadTopic(w http.ResponseWriter, r *http.Request) (*models.Topic, bool) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		h.NotFound(w, r)
		return nil, false
	}
	t, err := h.content.Topic(r.Context(), id)
	if errors.Is(err, repo.ErrNotFound) {
		h.NotFound(w, r)
		return nil, false
	}
	if err != nil {
		h.serverError(w, r, err)
		return nil, false
	}
	return t, true
}

func (h *Handlers) AdminTopic(w http.ResponseWriter, r *http.Request) {
	t, ok := h.loadTopic(w, r)
	if !ok {
		return
	}
	h.renderTopic(w, r, http.StatusOK, t, "")
}

func (h *Handlers) renderTopic(w http.ResponseWriter, r *http.Request, status int, t *models.Topic, errMsg string) {
	tasks, err := h.content.Tasks(r.Context(), t.ID)
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	published := 0
	for _, task := range tasks {
		if task.Published {
			published++
		}
	}
	h.page(w, r, status, "admin/topic", t.Title, map[string]any{
		"Topic": t, "Tasks": tasks, "Published": published, "Grades": grades(), "Error": errMsg,
	})
}

func (h *Handlers) AdminTopicUpdate(w http.ResponseWriter, r *http.Request) {
	t, ok := h.loadTopic(w, r)
	if !ok {
		return
	}
	in, err := topicInput(r)
	if err == nil {
		err = h.content.UpdateTopic(r.Context(), t.ID, in)
	}
	if msg, ok := userMessage(err); ok {
		edited := topicFromInput(in)
		edited.ID = t.ID
		h.renderTopic(w, r, http.StatusUnprocessableEntity, &edited, msg)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Тема сохранена")
	redirect(w, r, "/admin/topics/"+t.ID.Hex())
}

func (h *Handlers) AdminTopicDelete(w http.ResponseWriter, r *http.Request) {
	t, ok := h.loadTopic(w, r)
	if !ok {
		return
	}
	n, err := h.content.DeleteTopic(r.Context(), t.ID)
	if err != nil && !errors.Is(err, repo.ErrNotFound) {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", fmt.Sprintf("Тема «%s» удалена вместе с задачами (%d)", t.Title, n))
	redirect(w, r, "/admin/topics")
}

// --- задачи ---

func taskInput(r *http.Request) (service.TaskInput, error) {
	in := service.TaskInput{
		Statement:  r.PostFormValue("statement"),
		AnswerType: r.PostFormValue("answerType"),
		Answers:    r.PostFormValue("answers"),
		Published:  r.PostFormValue("published") == "on",
	}
	var ok bool
	if in.Order, ok = formInt(r, "order"); !ok {
		return in, service.ErrOrderInvalid
	}
	return in, nil
}

func (h *Handlers) renderTaskForm(w http.ResponseWriter, r *http.Request, status int, topic *models.Topic, task *models.Task, answers, errMsg string) {
	title := "Новая задача"
	if !task.ID.IsZero() {
		title = "Редактирование задачи"
	}
	h.page(w, r, status, "admin/task_form", title, map[string]any{
		"Topic": topic, "Task": task, "Answers": answers, "Error": errMsg,
	})
}

func (h *Handlers) AdminTaskNewPage(w http.ResponseWriter, r *http.Request) {
	topic, ok := h.loadTopic(w, r)
	if !ok {
		return
	}
	h.renderTaskForm(w, r, http.StatusOK, topic, &models.Task{AnswerType: "number", Published: true}, "", "")
}

func (h *Handlers) AdminTaskCreate(w http.ResponseWriter, r *http.Request) {
	topic, ok := h.loadTopic(w, r)
	if !ok {
		return
	}
	in, err := taskInput(r)
	if err == nil {
		_, err = h.content.CreateTask(r.Context(), topic.ID, in)
	}
	if msg, ok := userMessage(err); ok {
		task := &models.Task{Statement: in.Statement, AnswerType: in.AnswerType, Order: in.Order, Published: in.Published}
		h.renderTaskForm(w, r, http.StatusUnprocessableEntity, topic, task, in.Answers, msg)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Задача добавлена")
	if r.PostFormValue("then") == "new" {
		redirect(w, r, "/admin/topics/"+topic.ID.Hex()+"/tasks/new")
		return
	}
	redirect(w, r, "/admin/topics/"+topic.ID.Hex())
}

// loadTask достаёт тему и задачу из URL; при ошибке сам отвечает клиенту.
func (h *Handlers) loadTask(w http.ResponseWriter, r *http.Request) (*models.Topic, *models.Task, bool) {
	topic, ok := h.loadTopic(w, r)
	if !ok {
		return nil, nil, false
	}
	id, ok := parseID(chi.URLParam(r, "taskID"))
	if !ok {
		h.NotFound(w, r)
		return nil, nil, false
	}
	task, err := h.content.Task(r.Context(), topic.ID, id)
	if errors.Is(err, repo.ErrNotFound) {
		h.NotFound(w, r)
		return nil, nil, false
	}
	if err != nil {
		h.serverError(w, r, err)
		return nil, nil, false
	}
	return topic, task, true
}

func (h *Handlers) AdminTaskEditPage(w http.ResponseWriter, r *http.Request) {
	topic, task, ok := h.loadTask(w, r)
	if !ok {
		return
	}
	h.renderTaskForm(w, r, http.StatusOK, topic, task, strings.Join(task.Answers, "\n"), "")
}

func (h *Handlers) AdminTaskUpdate(w http.ResponseWriter, r *http.Request) {
	topic, task, ok := h.loadTask(w, r)
	if !ok {
		return
	}
	in, err := taskInput(r)
	if err == nil {
		err = h.content.UpdateTask(r.Context(), topic.ID, task.ID, in)
	}
	if msg, ok := userMessage(err); ok {
		edited := &models.Task{ID: task.ID, Statement: in.Statement, AnswerType: in.AnswerType, Order: in.Order, Published: in.Published}
		h.renderTaskForm(w, r, http.StatusUnprocessableEntity, topic, edited, in.Answers, msg)
		return
	}
	if err != nil {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Задача сохранена")
	redirect(w, r, "/admin/topics/"+topic.ID.Hex()+"#task-"+task.ID.Hex())
}

func (h *Handlers) AdminTaskDelete(w http.ResponseWriter, r *http.Request) {
	topic, task, ok := h.loadTask(w, r)
	if !ok {
		return
	}
	if err := h.content.DeleteTask(r.Context(), topic.ID, task.ID); err != nil && !errors.Is(err, repo.ErrNotFound) {
		h.serverError(w, r, err)
		return
	}
	setFlash(w, "ok", "Задача удалена")
	redirect(w, r, "/admin/topics/"+topic.ID.Hex())
}

func (h *Handlers) AdminTaskMove(w http.ResponseWriter, r *http.Request) {
	topic, task, ok := h.loadTask(w, r)
	if !ok {
		return
	}
	delta := 1
	if r.PostFormValue("dir") == "up" {
		delta = -1
	}
	if err := h.content.MoveTask(r.Context(), topic.ID, task.ID, delta); err != nil {
		h.serverError(w, r, err)
		return
	}
	redirect(w, r, "/admin/topics/"+topic.ID.Hex()+"#task-"+task.ID.Hex())
}
