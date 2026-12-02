package handlers

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"bmath/internal/models"
	"bmath/internal/repo"
	"bmath/internal/service"
	"bmath/web"
)

func TestPlural(t *testing.T) {
	cases := map[int]string{0: "учеников", 1: "ученик", 2: "ученика", 5: "учеников", 11: "учеников", 21: "ученик", 104: "ученика", 112: "учеников"}
	for n, want := range cases {
		if got := plural(n, "ученик", "ученика", "учеников"); got != want {
			t.Errorf("plural(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestSafeNext(t *testing.T) {
	cases := map[string]string{"/profile": "/profile", "//evil.com": "", "https://evil.com": "", "/\\evil.com": "", "": ""}
	for in, want := range cases {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// Все страницы должны парситься и рендериться без ошибок на типичных данных.
func TestTemplatesRender(t *testing.T) {
	rd, err := NewRenderer(web.FS, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	gid := [12]byte{1}
	student := &models.User{FirstName: "Аружан", LastName: "Кенжебаева", Login: "aruzhan.k", Role: models.RoleStudent, MustChangePassword: true}
	admin := &models.User{FirstName: "Учитель", Login: "admin", Role: models.RoleAdmin}
	groups := []models.Group{{ID: gid, Name: "6А"}}
	topic := models.Topic{ID: [12]byte{2}, Title: "Дроби", Grade: 5, Published: true}
	tasks := []models.Task{
		{ID: [12]byte{3}, TopicID: topic.ID, Statement: `Вычислите $\frac{1}{2}+\frac{1}{4}$`, AnswerType: "number", Answers: []string{"3/4"}, Published: true},
		{ID: [12]byte{4}, TopicID: topic.ID, Statement: "Как называется…", AnswerType: "text", Answers: []string{"корень"}},
	}

	pages := []struct {
		name string
		user *models.User
		data map[string]any
		want string
	}{
		{"auth/login", nil, map[string]any{"Error": "Неверный логин"}, "Неверный логин"},
		{"error", student, map[string]any{"Code": 404, "Message": "Нет"}, "404"},
		{"student/home", student, map[string]any{}, "Привет, Аружан!"},
		{"student/soon", student, map[string]any{}, "скоро"},
		{"student/profile", student, map[string]any{"GroupName": "6А"}, "aruzhan.k"},
		{"student/password", student, map[string]any{"First": true}, "Пропустить"},
		{"admin/groups", admin, map[string]any{"Groups": []service.GroupWithCount{{Group: groups[0], Students: 2}}}, "2 ученика"},
		{"admin/students", admin, map[string]any{"Groups": groups, "Selected": "", "Students": []studentRow{{User: models.User{FirstName: "Пётр", LastName: "Иванов", Login: "petr.i", LastActiveAt: &now}, GroupName: "6А"}}}, "petr.i"},
		{"admin/student_new", admin, map[string]any{"Groups": groups, "GroupID": "010000000000000000000000"}, "selected"},
		{"admin/students_bulk", admin, map[string]any{"Groups": groups, "Max": 200, "LineErrors": []service.BulkError{{LineNo: 3, Text: "x", Reason: "нужны фамилия и имя"}}}, "Строка 3"},
		{"admin/dashboard", admin, map[string]any{"Students": 3, "Groups": 1, "Topics": 2, "Tasks": 7}, "Темы"},
		{"admin/topics", admin, map[string]any{"ByGrade": []service.TopicsByGrade{{Grade: 5, Topics: []service.TopicWithCounts{{Topic: topic, Tasks: repo.TaskCounts{Total: 3, Published: 2}}}}}}, "опубликовано 2"},
		{"admin/topic_new", admin, map[string]any{"Grades": []int{5, 6, 7}, "Topic": models.Topic{Grade: 6, Published: true}}, `<option value="6" selected>`},
		{"admin/topic", admin, map[string]any{"Topic": &topic, "Tasks": tasks, "Published": 1, "Grades": []int{5, 6}}, `\frac{1}{2}`},
		{"admin/task_form", admin, map[string]any{"Topic": &topic, "Task": &models.Task{AnswerType: "number", Published: true}, "Answers": ""}, "Сохранить и добавить ещё"},
		{"admin/task_form", admin, map[string]any{"Topic": &topic, "Task": &tasks[1], "Answers": "корень"}, "/tasks/040000000000000000000000"},
		{"admin/cards", admin, map[string]any{"Cards": []service.Credentials{{FirstName: "Аружан", LastName: "К", Login: "aruzhan.k", Password: "abc234", GroupName: "6А"}}, "WithPasswords": true, "SiteURL": "http://x", "Text": "t"}, "abc234"},
	}
	for _, p := range pages {
		tpl, ok := rd.pages[p.name]
		if !ok {
			t.Errorf("нет шаблона %s", p.name)
			continue
		}
		var buf bytes.Buffer
		err := tpl.ExecuteTemplate(&buf, "layout", Page{Title: "T", User: p.user, Path: "/", Data: p.data})
		if err != nil {
			t.Errorf("%s: %v", p.name, err)
			continue
		}
		out := buf.String()
		if !strings.Contains(out, p.want) {
			t.Errorf("%s: нет %q в выводе", p.name, p.want)
		}
		if strings.Contains(out, "<no value>") {
			t.Errorf("%s: в выводе есть <no value>", p.name)
		}
	}
}
