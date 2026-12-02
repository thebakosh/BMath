// Package seed — начальные данные: учётная запись учителя и демо-темы с задачами.
package seed

import (
	"context"
	"fmt"
	"log/slog"

	"bmath/internal/config"
	"bmath/internal/service"
)

// Run создаёт админа из ADMIN_LOGIN / ADMIN_PASSWORD, если его ещё нет,
// и демо-контент, если включён SEED_DEMO и тем в базе ещё нет.
func Run(ctx context.Context, cfg *config.Config, auth *service.Auth, content *service.Content) error {
	if cfg.AdminPassword == "" {
		slog.Warn("ADMIN_PASSWORD не задан — админ не создаётся (если он уже есть в базе, всё в порядке)")
	} else {
		created, err := auth.EnsureAdmin(ctx, cfg.AdminLogin, cfg.AdminPassword)
		if err != nil {
			return err
		}
		if created {
			slog.Info("создан админ", "login", cfg.AdminLogin)
		}
	}

	if cfg.SeedDemo {
		return demoContent(ctx, content)
	}
	return nil
}

type demoTask struct {
	statement  string
	answerType string
	answers    string
}

type demoTopic struct {
	title, description string
	grade              int
	tasks              []demoTask
}

var demo = []demoTopic{
	{
		title:       "Обыкновенные дроби",
		description: "Сложение, умножение и сокращение дробей.",
		grade:       5,
		tasks: []demoTask{
			{`Вычислите: $\frac{1}{2} + \frac{1}{4}$`, "number", "3/4"},
			{`Вычислите: $\frac{2}{3} \cdot \frac{3}{5}$`, "number", "2/5"},
			{`Сократите дробь $\frac{12}{18}$.`, "number", "2/3"},
			{`Вычислите: $1 - \frac{3}{8}$`, "number", "5/8"},
			{`Запишите дробь $\frac{3}{5}$ в виде десятичной.`, "number", "0,6"},
			{`Найдите $\frac{2}{7}$ от числа $21$.`, "number", "6"},
		},
	},
	{
		title:       "Десятичные дроби",
		description: "Действия с десятичными дробями и округление.",
		grade:       6,
		tasks: []demoTask{
			{`Вычислите: $0{,}5 + 0{,}25$`, "number", "0,75"},
			{`Вычислите: $1{,}2 \cdot 3$`, "number", "3,6"},
			{`Вычислите: $4{,}8 : 1{,}6$`, "number", "3"},
			{`Округлите $3{,}146$ до сотых.`, "number", "3,15"},
			{`Вычислите: $10 - 2{,}75$`, "number", "7,25"},
		},
	},
	{
		title:       "Линейные уравнения",
		description: "Уравнения вида $ax + b = c$.",
		grade:       7,
		tasks: []demoTask{
			{`Решите уравнение: $2x + 3 = 11$`, "number", "4"},
			{`Решите уравнение: $3(x - 2) = 12$`, "number", "6"},
			{`Решите уравнение: $\frac{x}{4} = 2{,}5$`, "number", "10"},
			{`Решите уравнение: $7 - x = 10$`, "number", "-3"},
			{`Решите уравнение: $4x + 1 = 2x$`, "number", "-1/2"},
			{"Как называется значение переменной, при котором уравнение обращается в верное равенство?\nОтвет — одно слово.", "text", "корень"},
		},
	},
}

func demoContent(ctx context.Context, content *service.Content) error {
	n, err := content.CountTopics(ctx)
	if err != nil || n > 0 {
		return err
	}
	tasks := 0
	for _, dt := range demo {
		topic, err := content.CreateTopic(ctx, service.TopicInput{
			Title: dt.title, Description: dt.description, Grade: dt.grade, Published: true,
		})
		if err != nil {
			return fmt.Errorf("демо-тема %q: %w", dt.title, err)
		}
		for _, t := range dt.tasks {
			_, err := content.CreateTask(ctx, topic.ID, service.TaskInput{
				Statement: t.statement, AnswerType: t.answerType, Answers: t.answers, Published: true,
			})
			if err != nil {
				return fmt.Errorf("демо-задача %q: %w", t.statement, err)
			}
			tasks++
		}
	}
	slog.Info("созданы демо-темы", "topics", len(demo), "tasks", tasks)
	return nil
}
