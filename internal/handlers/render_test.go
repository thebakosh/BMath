package handlers

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
	"time"

	"bmath/internal/backup"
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

	view := &service.TopicView{
		Topic: &topic, Total: 2, Solved: 1, Next: 2,
		Items: []service.TaskItem{{N: 1, Task: tasks[0], Status: "solved"}, {N: 2, Task: tasks[1], Status: "new"}},
	}
	view.Current = &view.Items[0]

	tp := service.TopicProgress{Topic: topic, Total: 4, Solved: 3, Started: 3, Attempts: 5}
	sum := service.Summarize([]service.TopicProgress{tp, {Topic: models.Topic{ID: [12]byte{9}, Title: "Уравнения", Grade: 7}, Total: 2}})
	board := &service.Leaderboard{Scope: "group", Count: 12, Rows: []service.LeaderRow{{Place: 1, User: models.User{FirstName: "Пётр", Coins: 9}}}, Me: &service.LeaderRow{Place: 12, User: *student, Me: true}}
	today := time.Now().UTC().Format(models.DayLayout)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(models.DayLayout)
	streaky := &models.User{FirstName: "Аружан", Login: "a", Role: models.RoleStudent, Streak: 6, BestStreak: 9, StreakDay: today}
	lapsing := &models.User{FirstName: "Аружан", Login: "a", Role: models.RoleStudent, Streak: 3, BestStreak: 3, StreakDay: yesterday}
	fancy := &models.User{ID: [12]byte{5}, FirstName: "Пётр", LastName: "Сидоров", Login: "petr.s", Role: models.RoleStudent, Nickname: "Матрица_7", AvatarVersion: 1700000000000}
	fancyBoard := &service.Leaderboard{Scope: "all", Count: 2, Rows: []service.LeaderRow{{Place: 1, User: *fancy}, {Place: 2, User: *student, Me: true}}}
	matrix := &service.Matrix{Topics: []service.TopicProgress{{Topic: topic, Total: 4}}, Rows: []service.MatrixRow{{Student: *student, GroupName: "6А", Cells: []service.TopicProgress{tp}, Summary: service.Summarize([]service.TopicProgress{tp})}}}

	pages := []struct {
		name string
		user *models.User
		data map[string]any
		want string
	}{
		{"auth/login", nil, map[string]any{"Error": "Неверный логин"}, "Неверный логин"},
		{"error", student, map[string]any{"Code": 404, "Message": "Нет"}, "404"},
		{"student/home", student, map[string]any{"Home": &service.Home{Continue: &tp, Pending: []service.PendingTask{{TopicID: topic.ID, TopicTitle: "Дроби", N: 2, Statement: "Найдите $x$"}}, Summary: sum}, "GroupPlace": 2, "AllPlace": 5, "Board": board}, "Привет, Аружан!"},
		{"student/home", student, map[string]any{"Home": &service.Home{}, "GroupPlace": 0, "AllPlace": 0, "Board": &service.Leaderboard{Scope: "group", NoGroup: true}}, "Отложенных задач нет"},
		{"student/home", student, map[string]any{"Home": &service.Home{Continue: &tp}, "Board": board}, "/topics/020000000000000000000000"},
		{"student/progress", student, map[string]any{"Summary": sum, "ByGrade": service.ByGrade(sum.Topics), "GroupPlace": 1, "AllPlace": 3}, "в процессе"},
		{"student/leaderboard", student, map[string]any{"Board": board}, "(ты)"},
		{"student/profile", student, map[string]any{"GroupName": "6А"}, "aruzhan.k"},
		{"student/home", streaky, map[string]any{"Home": &service.Home{}, "Board": board}, "рекорд 9"},
		{"student/home", lapsing, map[string]any{"Home": &service.Home{}, "Board": board}, "чтобы не прервать"},
		{"student/home", student, map[string]any{"Home": &service.Home{}, "Board": board}, "Решай хотя бы одну задачу в день"},
		{"student/topics", streaky, map[string]any{"ByGrade": service.ByGrade(sum.Topics)}, `id="streak-badge"`},
		{"student/profile", fancy, map[string]any{"GroupName": "6А"}, "/avatars/050000000000000000000000?v="},
		{"student/leaderboard", student, map[string]any{"Board": fancyBoard}, "Матрица_7"},
		{"admin/leaderboard", admin, map[string]any{"Board": fancyBoard, "Groups": groups, "Selected": "", "GroupName": ""}, "ник: Матрица_7"},
		{"admin/student", admin, map[string]any{"Student": fancy, "Groups": groups, "Form": map[string]any{}, "Summary": sum}, "/nickname/reset"},
		{"student/password", student, map[string]any{"First": true}, "Пропустить"},
		{"admin/groups", admin, map[string]any{"Groups": []service.GroupWithCount{{Group: groups[0], Students: 2}}}, "2 ученика"},
		{"admin/students", admin, map[string]any{"Query": url.Values{"sort": {"coins"}, "dir": {"desc"}}, "Total": 1, "Groups": groups, "Selected": "", "Students": []studentRow{{User: models.User{FirstName: "Пётр", LastName: "Иванов", Login: "petr.i", LastActiveAt: &now}, GroupName: "6А"}}}, "petr.i"},
		{"admin/student_new", admin, map[string]any{"Groups": groups, "GroupID": "010000000000000000000000"}, "selected"},
		{"admin/students_bulk", admin, map[string]any{"Groups": groups, "Max": 200, "LineErrors": []service.BulkError{{LineNo: 3, Text: "x", Reason: "нужны фамилия и имя"}}}, "Строка 3"},
		{"admin/dashboard", admin, map[string]any{"Students": int64(3), "Groups": int64(1), "Topics": int64(2), "Tasks": int64(7), "Activity": &service.Activity{SolvedToday: 2, Days: []service.DayCount{{Date: now, N: 2}}, MaxDay: 2}}, "Решено сегодня"},
		{"admin/student", admin, map[string]any{"Student": student, "GroupName": "6А", "Groups": groups, "Form": map[string]any{"FirstName": "Аружан", "Error": "Логин занят"}, "Summary": sum, "Topics": sum.Topics, "Attempts": []service.AttemptRow{{Attempt: models.Attempt{Answer: "0,7", CreatedAt: now}, Task: &tasks[0], Topic: &topic}, {Attempt: models.Attempt{Answer: "1", Correct: true}}}, "Coins": []models.CoinTransaction{{Amount: 3, Reason: "manual", Comment: "олимпиада"}, {Amount: -3, Reason: "reset"}}}, "учитель: олимпиада"},
		{"admin/progress", admin, map[string]any{"Matrix": matrix, "Rows": matrix.Rows, "Groups": groups, "Query": url.Values{"sort": {"name"}, "dir": {"asc"}}}, "hsl(97 70% 85%)"},
		{"admin/progress", admin, map[string]any{"Matrix": matrix, "Rows": matrix.Rows, "Groups": groups, "Query": url.Values{}, "TopicMode": true, "Topic": topic.ID.Hex()}, "Последняя активность"},
		{"admin/leaderboard", admin, map[string]any{"Board": board, "Groups": groups, "Selected": "", "GroupName": ""}, "Сброс рейтинга"},
		{"admin/backups", admin, map[string]any{"Keep": 7, "MailTo": "", "Backups": []backup.Stored{{CreatedAt: now, Kind: "auto", Size: 12345, InDB: true}, {CreatedAt: now, Kind: "manual", Size: 2 << 20, EmailError: "535 auth failed"}}}, "Письмо не ушло: 535 auth failed"},
		{"admin/backups", admin, map[string]any{"Keep": 7, "MailTo": "t@example.com"}, "уходит письмом на <b>t@example.com</b>"},
		{"admin/import", admin, map[string]any{"Max": 2000, "Error": "Ошибки", "Errors": []service.ImportError{{Where: "строка 3", Reason: "класс"}}}, "строка 3: класс"},
		{"admin/topics", admin, map[string]any{"ByGrade": []service.TopicsByGrade{{Grade: 5, Topics: []service.TopicWithCounts{{Topic: topic, Tasks: repo.TaskCounts{Total: 3, Published: 2}}}}}}, "опубликовано 2"},
		{"admin/topic_new", admin, map[string]any{"Grades": []int{5, 6, 7}, "Topic": models.Topic{Grade: 6, Published: true}}, `<option value="6" selected>`},
		{"admin/topic", admin, map[string]any{"Topic": &topic, "Tasks": tasks, "Published": 1, "Grades": []int{5, 6}}, `\frac{1}{2}`},
		{"admin/task_form", admin, map[string]any{"Topic": &topic, "Task": &models.Task{AnswerType: "number", Published: true}, "Answers": ""}, "Сохранить и добавить ещё"},
		{"admin/task_form", admin, map[string]any{"Topic": &topic, "Task": &tasks[1], "Answers": "корень"}, "/tasks/040000000000000000000000"},
		{"student/topics", student, map[string]any{"ByGrade": service.ByGrade(sum.Topics)}, "3/4 · 75%"},
		{"student/task", student, map[string]any{"View": view}, `hx-post="/tasks/030000000000000000000000/answer"`},
		{"student/task", student, map[string]any{"View": view}, "ring-2 ring-indigo-500"},
		{"student/task", admin, map[string]any{"View": &service.TopicView{Topic: &topic, Items: view.Items, Current: &view.Items[1], Total: 2, Preview: true, Prev: 1}}, "Режим учителя"},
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

// Фрагмент ответа: сообщение + out-of-band обновления баланса, кружка и прогресса.
func TestAnswerFragment(t *testing.T) {
	rd, err := NewRenderer(web.FS, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	topic := models.Topic{ID: [12]byte{2}, Title: "Дроби"}
	view := &service.TopicView{Topic: &topic, Total: 2, Solved: 1, Items: []service.TaskItem{
		{N: 1, Task: models.Task{ID: [12]byte{3}, Published: true}, Status: "solved"},
		{N: 2, Task: models.Task{ID: [12]byte{4}, Published: true}, Status: "new"},
	}}
	cases := []struct {
		res       service.AnswerResult
		want      []string
		forbidden []string
	}{
		{service.AnswerResult{Correct: true, FirstSolve: true, Coins: 7}, []string{"Верно!", "+1 BCoin", `id="coin-balance" hx-swap-oob="true"`, "7 🪙", `id="circle-1" hx-swap-oob="true"`, "bg-emerald-500", `id="topic-progress" hx-swap-oob="true"`, "Решено 1 из 2", "/tasks/2", "Следующая"}, nil},
		{service.AnswerResult{Correct: true, Coins: 7}, []string{"повторно не начисляется"}, []string{"+1 BCoin"}},
		{service.AnswerResult{Correct: true, FirstSolve: true, Coins: 8, Streak: 5, StreakUp: true}, []string{"Серия: 5 дней подряд!", `id="streak-badge" hx-swap-oob="true"`, "bg-orange-100"}, nil},
		{service.AnswerResult{Correct: true, FirstSolve: true, Coins: 8, Streak: 1, StreakUp: true}, []string{"Серия началась"}, nil},
		{service.AnswerResult{Correct: true, FirstSolve: true, Coins: 8, Streak: 5}, nil, []string{"streak-badge", "Серия"}},
		{service.AnswerResult{Coins: 7}, []string{"Неверно"}, []string{"Верно"}},
		{service.AnswerResult{TooFast: true}, []string{"Не так быстро"}, nil},
		{service.AnswerResult{Empty: true}, []string{"Введи ответ"}, nil},
		{service.AnswerResult{NotNumber: true}, []string{"Нужно ввести число", "Попытка не засчитана"}, []string{"Неверно"}},
		{service.AnswerResult{Correct: true, Preview: true}, []string{"Режим учителя"}, []string{"coin-balance"}},
	}
	for i, c := range cases {
		c.res.View, c.res.Item = view, &view.Items[0]
		var buf bytes.Buffer
		if err := rd.base.ExecuteTemplate(&buf, "answer_result", &c.res); err != nil {
			t.Fatalf("случай %d: %v", i, err)
		}
		out := buf.String()
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("случай %d: нет %q", i, w)
			}
		}
		for _, f := range c.forbidden {
			if strings.Contains(out, f) {
				t.Errorf("случай %d: лишнее %q", i, f)
			}
		}
	}
}

// Никнейм никогда не показывается без имени и фамилии; без аватара — кружок с инициалами.
func TestPersonAndAvatarPartials(t *testing.T) {
	rd, err := NewRenderer(web.FS, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	render := func(name string, data any) string {
		var buf bytes.Buffer
		if err := rd.base.ExecuteTemplate(&buf, name, data); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	nick := models.User{ID: [12]byte{7}, FirstName: "Аружан", LastName: "Кенжебаева", Nickname: "<b>Звезда</b>", AvatarVersion: 42}
	out := render("person", nick)
	for _, want := range []string{"&lt;b&gt;Звезда&lt;/b&gt;", "Аружан Кенжебаева"} {
		if !strings.Contains(out, want) {
			t.Errorf("person с ником: нет %q в %s", want, out)
		}
	}
	plain := models.User{ID: [12]byte{8}, FirstName: "Пётр", LastName: "Иванов"}
	if out := render("person", plain); !strings.Contains(out, "Пётр Иванов") {
		t.Errorf("person без ника: %s", out)
	}

	out = render("avatar", map[string]any{"U": nick, "S": "size-8"})
	if !strings.Contains(out, `src="/avatars/070000000000000000000000?v=16"`) {
		t.Errorf("avatar с картинкой: %s", out)
	}
	out = render("avatar", map[string]any{"U": plain, "S": "size-8"})
	if !strings.Contains(out, ">ПИ<") || strings.Contains(out, "<img") {
		t.Errorf("avatar без картинки должен показать инициалы: %s", out)
	}
}
