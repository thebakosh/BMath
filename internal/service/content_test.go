package service

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseAnswers(t *testing.T) {
	got := ParseAnswers(" 0,5 \r\n1/2; 0,5\n\n;  корень ")
	want := []string{"0,5", "1/2", "корень"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseAnswers = %q, want %q", got, want)
	}
	if ParseAnswers(" \n ; ") != nil {
		t.Fatal("пустой ввод — нет ответов")
	}
}

func TestTaskInputValidate(t *testing.T) {
	ok := TaskInput{Statement: " Вычислите $1+1$\r\n", AnswerType: "number", Answers: "2"}
	answers, err := ok.validate()
	if err != nil || len(answers) != 1 || ok.Statement != "Вычислите $1+1$" {
		t.Fatalf("валидная задача: %v %q %q", err, answers, ok.Statement)
	}

	cases := []struct {
		in   TaskInput
		want error
	}{
		{TaskInput{Statement: " ", AnswerType: "number", Answers: "1"}, ErrStatementRequired},
		{TaskInput{Statement: "x", AnswerType: "date", Answers: "1"}, ErrAnswerTypeInvalid},
		{TaskInput{Statement: "x", AnswerType: "number", Answers: " ; "}, ErrAnswersRequired},
		{TaskInput{Statement: "x", AnswerType: "number", Answers: "1", Order: -1}, ErrOrderInvalid},
		{TaskInput{Statement: strings.Repeat("x", 5001), AnswerType: "text", Answers: "a"}, ErrStatementTooLong},
		{TaskInput{Statement: "x", AnswerType: "text", Answers: strings.Repeat("a;", 21)}, nil}, // повторы схлопываются
	}
	for i, c := range cases {
		_, err := c.in.validate()
		if !errors.Is(err, c.want) {
			t.Errorf("случай %d: ошибка %v, ожидалась %v", i, err, c.want)
		}
	}

	bad := TaskInput{Statement: "x", AnswerType: "number", Answers: "3/4\nтри четверти"}
	if _, err := bad.validate(); err == nil || !strings.Contains(err.Error(), "три четверти") {
		t.Errorf("нечисловой ответ должен отклоняться с указанием значения: %v", err)
	}
	text := TaskInput{Statement: "x", AnswerType: "text", Answers: "три четверти"}
	if _, err := text.validate(); err != nil {
		t.Errorf("для текстового типа любой ответ допустим: %v", err)
	}
}

func TestTopicInputValidate(t *testing.T) {
	in := TopicInput{Title: "  Дроби  ", Grade: 5}
	if err := in.validate(); err != nil || in.Title != "Дроби" {
		t.Fatalf("валидная тема: %v %q", err, in.Title)
	}
	for _, c := range []struct {
		in   TopicInput
		want error
	}{
		{TopicInput{Title: "", Grade: 5}, ErrTopicTitleRequired},
		{TopicInput{Title: "x", Grade: 4}, ErrTopicGrade},
		{TopicInput{Title: "x", Grade: 12}, ErrTopicGrade},
		{TopicInput{Title: "x", Grade: 7, Order: 10000}, ErrOrderInvalid},
	} {
		if err := c.in.validate(); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, ожидалась %v", c.in, err, c.want)
		}
	}
}
