package service

import (
	"strings"
	"testing"

	"bmath/internal/models"
)

func TestParseImportCSV(t *testing.T) {
	csv := bom + "тема;класс;условие;тип;ответы;опубликована\r\n" +
		"Дроби;5;\"Вычислите $\\frac{1}{2}+\\frac{1}{4}$; запишите дробью\";число;3/4|0,75;\n" +
		"Дроби;5;Сократите $\\frac{4}{8}$;;1/2;нет\n" +
		"\n" +
		"Термины;6;Как называется верхнее число дроби?;текст;Числитель;да\n"
	topics, errs := ParseImport([]byte(csv))
	if len(errs) > 0 {
		t.Fatalf("ошибки: %v", errs)
	}
	if len(topics) != 2 {
		t.Fatalf("тем %d, ожидалось 2", len(topics))
	}
	fr := topics[0]
	if fr.Title != "Дроби" || fr.Grade != 5 || len(fr.Tasks) != 2 {
		t.Fatalf("первая тема: %+v", fr)
	}
	if !strings.Contains(fr.Tasks[0].Statement, "; запишите") {
		t.Errorf("разделитель внутри кавычек разрезал условие: %q", fr.Tasks[0].Statement)
	}
	if got := ParseAnswers(fr.Tasks[0].Answers); len(got) != 2 || got[1] != "0,75" {
		t.Errorf("ответы: %v", got)
	}
	if !fr.Tasks[0].Published || fr.Tasks[1].Published {
		t.Errorf("опубликованность: %v %v", fr.Tasks[0].Published, fr.Tasks[1].Published)
	}
	if fr.Tasks[1].AnswerType != "number" {
		t.Errorf("тип по умолчанию: %q", fr.Tasks[1].AnswerType)
	}
	if topics[1].Tasks[0].AnswerType != "text" || topics[1].Tasks[0].Where != "строка 5" {
		t.Errorf("вторая тема: %+v", topics[1].Tasks[0])
	}
}

func TestParseImportCSVComma(t *testing.T) {
	csv := "topic,grade,statement,answers\nFractions,5,\"2+2, then?\",4\n"
	topics, errs := ParseImport([]byte(csv))
	if len(errs) > 0 || len(topics) != 1 || topics[0].Tasks[0].Statement != "2+2, then?" {
		t.Fatalf("topics=%+v errs=%v", topics, errs)
	}
}

func TestParseImportErrors(t *testing.T) {
	cases := map[string]string{
		"":                    "пустой",
		"тема;условие\nА;Б\n": "нужны столбцы",
		"тема;класс;условие;ответы\nА;пять;Б;1\n":                                                "не число",
		"тема;класс;условие;ответы\nА;4;Б;1\n":                                                   "класс",
		"тема;класс;условие;ответы\nА;5;Б;abc\n":                                                 "не число",
		"тема;класс;условие;ответы\nА;5;;1\n":                                                    "условие",
		"тема;класс;условие;тип;ответы\nА;5;Б;x;1\n":                                             "тип ответа",
		`{"topics": [{"title": "", "grade": 5, "tasks": [{"statement": "x", "answers": "1"}]}]}`: "название",
		`{"topics": [{"title": "А", "grade": 5}]}`:                                               "нет задач",
		`{"topics": [`: "JSON",
	}
	for in, want := range cases {
		_, errs := ParseImport([]byte(in))
		if len(errs) == 0 {
			t.Errorf("%q: ошибок нет, ожидалась «%s»", in, want)
			continue
		}
		var all []string
		for _, e := range errs {
			all = append(all, e.Error())
		}
		if !strings.Contains(strings.Join(all, " | "), want) {
			t.Errorf("%q: %v, ожидалось «%s»", in, all, want)
		}
	}
}

func TestParseImportJSON(t *testing.T) {
	js := `[{"title": "  Дроби ", "grade": 5, "published": true, "tasks": [
	  {"statement": "Вычислите $\\frac12$", "answers": ["1/2", 0.5]},
	  {"statement": "Слово", "answerType": "текст", "answers": "корень; Корни", "published": false}
	]}]`
	topics, errs := ParseImport([]byte(js))
	if len(errs) > 0 {
		t.Fatalf("ошибки: %v", errs)
	}
	tp := topics[0]
	if tp.Title != "Дроби" || !tp.HasPublished || !tp.Published {
		t.Fatalf("тема: %+v", tp.TopicInput)
	}
	if got := ParseAnswers(tp.Tasks[0].Answers); len(got) != 2 || got[1] != "0.5" {
		t.Errorf("ответы-числа: %v", got)
	}
	if !tp.Tasks[0].Published || tp.Tasks[1].Published || tp.Tasks[1].AnswerType != "text" {
		t.Errorf("задачи: %+v", tp.Tasks)
	}
}

func TestTopicProgressState(t *testing.T) {
	cases := []struct {
		tp    TopicProgress
		state string
		pct   int
	}{
		{TopicProgress{Total: 5}, TopicStateNew, 0},
		{TopicProgress{Total: 5, Started: 1}, TopicStateProgress, 0},
		{TopicProgress{Total: 3, Solved: 2, Started: 3}, TopicStateProgress, 66},
		{TopicProgress{Total: 3, Solved: 3, Started: 3}, TopicStateDone, 100},
		{TopicProgress{}, TopicStateNew, 0},
	}
	for i, c := range cases {
		if c.tp.State() != c.state || c.tp.Percent() != c.pct {
			t.Errorf("%d: %s %d%%, ожидалось %s %d%%", i, c.tp.State(), c.tp.Percent(), c.state, c.pct)
		}
	}
	sum := Summarize([]TopicProgress{cases[2].tp, cases[3].tp, cases[0].tp})
	if sum.Solved != 5 || sum.Total != 11 || sum.TopicsDone != 1 || sum.Percent() != 45 {
		t.Errorf("итог: %+v %d%%", sum, sum.Percent())
	}
	g := ByGrade([]TopicProgress{{Topic: topicOfGrade(5)}, {Topic: topicOfGrade(5)}, {Topic: topicOfGrade(7)}})
	if len(g) != 2 || len(g[0].Topics) != 2 || g[1].Grade != 7 {
		t.Errorf("по классам: %+v", g)
	}
}

func topicOfGrade(g int) models.Topic { return models.Topic{Grade: g} }
