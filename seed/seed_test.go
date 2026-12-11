package seed

import (
	"testing"

	"bmath/internal/answer"
	"bmath/internal/service"
)

// Демо-ответы должны проходить ту же проверку, что и ввод учителя.
func TestDemoAnswersValid(t *testing.T) {
	for _, topic := range demo {
		if topic.grade < service.MinGrade || topic.grade > service.MaxGrade {
			t.Errorf("тема %q: класс %d вне диапазона", topic.title, topic.grade)
		}
		for _, task := range topic.tasks {
			answers := service.ParseAnswers(task.answers)
			if len(answers) == 0 {
				t.Errorf("%q: нет ответов", task.statement)
			}
			for _, a := range answers {
				if !answer.Check(answer.Type(task.answerType), a, answers) {
					t.Errorf("%q: ответ %q не проходит собственную проверку", task.statement, a)
				}
			}
		}
	}
}
