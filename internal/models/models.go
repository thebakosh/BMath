// Package models содержит структуры документов MongoDB.
package models

import (
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type Role string

const (
	RoleStudent Role = "student"
	RoleAdmin   Role = "admin"
)

type User struct {
	ID                 bson.ObjectID  `bson:"_id,omitempty"`
	FirstName          string         `bson:"firstName"`
	LastName           string         `bson:"lastName"`
	Login              string         `bson:"login"`
	Nickname           string         `bson:"nickname,omitempty"`      // придумывает сам ученик; показывается только вместе с именем
	AvatarVersion      int64          `bson:"avatarVersion,omitempty"` // 0 — аватара нет; иначе время загрузки (для ссылки без кэша)
	PasswordHash       string         `bson:"passwordHash"`
	MustChangePassword bool           `bson:"mustChangePassword"` // предложить сменить при первом входе
	Role               Role           `bson:"role"`
	GroupID            *bson.ObjectID `bson:"groupId"` // у админа nil
	Coins              int            `bson:"coins"`
	LastSolvedAt       *time.Time     `bson:"lastSolvedAt,omitempty"` // тай-брейк в лидерборде
	Streak             int            `bson:"streak,omitempty"`       // серия: дней подряд с решённой задачей (по день StreakDay)
	BestStreak         int            `bson:"bestStreak,omitempty"`   // рекорд серии
	StreakDay          string         `bson:"streakDay,omitempty"`    // последний день с решённой задачей, DayLayout в часовом поясе школы
	LastActiveAt       *time.Time     `bson:"lastActiveAt,omitempty"`
	Blocked            bool           `bson:"blocked"`
	CreatedAt          time.Time      `bson:"createdAt"`
	UpdatedAt          time.Time      `bson:"updatedAt"`
}

func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }

func (u *User) FullName() string {
	switch {
	case u.LastName == "":
		return u.FirstName
	case u.FirstName == "":
		return u.LastName
	}
	return u.LastName + " " + u.FirstName
}

// Методы ниже — с получателем-значением: их вызывают из шаблонов и для копий (dict, range).

// Name — «Имя Фамилия», так ученика видят другие ученики (рядом с никнеймом).
func (u User) Name() string {
	switch {
	case u.LastName == "":
		return u.FirstName
	case u.FirstName == "":
		return u.LastName
	}
	return u.FirstName + " " + u.LastName
}

// Initials — буквы для аватара-заглушки: «ИФ».
func (u User) Initials() string {
	out := ""
	for _, s := range []string{u.FirstName, u.LastName} {
		for _, r := range s {
			out += strings.ToUpper(string(r))
			break
		}
	}
	if out == "" {
		return "?"
	}
	return out
}

// AvatarURL — ссылка на картинку аватара или "", если его нет. Версия в ссылке меняется
// при каждой загрузке, поэтому браузер может кэшировать картинку надолго.
func (u User) AvatarURL() string {
	if u.AvatarVersion == 0 {
		return ""
	}
	return "/avatars/" + u.ID.Hex() + "?v=" + strconv.FormatInt(u.AvatarVersion, 36)
}

// Avatar — картинка аватара (JPEG 256×256). Хранится отдельно от пользователя,
// чтобы списки учеников не тянули из базы лишние килобайты. _id = id пользователя.
type Avatar struct {
	UserID    bson.ObjectID `bson:"_id"`
	Data      []byte        `bson:"data"`
	UpdatedAt time.Time     `bson:"updatedAt"`
}

type Group struct {
	ID        bson.ObjectID `bson:"_id,omitempty"`
	Name      string        `bson:"name"`
	CreatedAt time.Time     `bson:"createdAt"`
}

type Topic struct {
	ID          bson.ObjectID `bson:"_id,omitempty"`
	Title       string        `bson:"title"`
	Description string        `bson:"description"`
	Grade       int           `bson:"grade"` // 5..11, для группировки в списке
	Order       int           `bson:"order"`
	Published   bool          `bson:"published"`
	CreatedAt   time.Time     `bson:"createdAt"`
	UpdatedAt   time.Time     `bson:"updatedAt"`
}

type Task struct {
	ID         bson.ObjectID `bson:"_id,omitempty"`
	TopicID    bson.ObjectID `bson:"topicId"`
	Order      int           `bson:"order"`
	Statement  string        `bson:"statement"`  // текст с LaTeX в $...$
	AnswerType string        `bson:"answerType"` // "number" | "text"
	Answers    []string      `bson:"answers"`    // допустимые ответы
	Published  bool          `bson:"published"`
	CreatedAt  time.Time     `bson:"createdAt"`
	UpdatedAt  time.Time     `bson:"updatedAt"`
}

// Статусы задачи у ученика. «new» в базе не хранится — это отсутствие записи.
const (
	StatusNew     = "new"
	StatusSkipped = "skipped"
	StatusSolved  = "solved"
)

// TaskStatus — состояние задачи у конкретного ученика. Уникальный индекс (userId, taskId).
type TaskStatus struct {
	ID            bson.ObjectID `bson:"_id,omitempty"`
	UserID        bson.ObjectID `bson:"userId"`
	TaskID        bson.ObjectID `bson:"taskId"`
	TopicID       bson.ObjectID `bson:"topicId"`
	Status        string        `bson:"status"`
	Attempts      int           `bson:"attempts"`
	FirstSolvedAt *time.Time    `bson:"firstSolvedAt,omitempty"`
	UpdatedAt     time.Time     `bson:"updatedAt"`
}

// Attempt — одна попытка ответа (лог для учителя).
type Attempt struct {
	ID        bson.ObjectID `bson:"_id,omitempty"`
	UserID    bson.ObjectID `bson:"userId"`
	TaskID    bson.ObjectID `bson:"taskId"`
	Answer    string        `bson:"answer"`
	Correct   bool          `bson:"correct"`
	CreatedAt time.Time     `bson:"createdAt"`
}

const (
	CoinReasonTaskSolved = "task_solved"
	CoinReasonManual     = "manual"
	CoinReasonReset      = "reset"
)

type CoinTransaction struct {
	ID        bson.ObjectID  `bson:"_id,omitempty"`
	UserID    bson.ObjectID  `bson:"userId"`
	Amount    int            `bson:"amount"`
	Reason    string         `bson:"reason"`
	TaskID    *bson.ObjectID `bson:"taskId,omitempty"`
	Comment   string         `bson:"comment,omitempty"`
	AdminID   *bson.ObjectID `bson:"adminId,omitempty"`
	CreatedAt time.Time      `bson:"createdAt"`
}

// Session — серверная сессия. В _id хранится HMAC от токена из cookie,
// поэтому утечка базы не даёт готовых токенов для входа.
type Session struct {
	ID        string        `bson:"_id"`
	UserID    bson.ObjectID `bson:"userId"`
	ExpiresAt time.Time     `bson:"expiresAt"`
	CreatedAt time.Time     `bson:"createdAt"`
}

// DayLayout — формат дня для серий: "2006-01-02" в часовом поясе школы.
const DayLayout = "2006-01-02"

// NextStreak — серия после решения задачи в день today.
// Уже решал сегодня — без изменений, решал вчера — +1, иначе серия начинается заново.
func NextStreak(prevDay string, prev int, today, yesterday string) int {
	switch prevDay {
	case today:
		return max(prev, 1)
	case yesterday:
		return prev + 1
	}
	return 1
}

// StreakOn — серия на момент now (now — в часовом поясе школы). Серия жива, пока задача решена
// сегодня или вчера; done — сегодня задача уже решена, иначе серию ещё можно продлить до полуночи.
func (u User) StreakOn(now time.Time) (days int, done bool) {
	switch u.StreakDay {
	case now.Format(DayLayout):
		return u.Streak, true
	case now.AddDate(0, 0, -1).Format(DayLayout):
		return u.Streak, false
	}
	return 0, false
}
