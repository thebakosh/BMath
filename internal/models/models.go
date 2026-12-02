// Package models содержит структуры документов MongoDB.
package models

import (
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
	PasswordHash       string         `bson:"passwordHash"`
	MustChangePassword bool           `bson:"mustChangePassword"` // предложить сменить при первом входе
	Role               Role           `bson:"role"`
	GroupID            *bson.ObjectID `bson:"groupId"` // у админа nil
	Coins              int            `bson:"coins"`
	LastSolvedAt       *time.Time     `bson:"lastSolvedAt,omitempty"` // тай-брейк в лидерборде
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

// Session — серверная сессия. В _id хранится HMAC от токена из cookie,
// поэтому утечка базы не даёт готовых токенов для входа.
type Session struct {
	ID        string        `bson:"_id"`
	UserID    bson.ObjectID `bson:"userId"`
	ExpiresAt time.Time     `bson:"expiresAt"`
	CreatedAt time.Time     `bson:"createdAt"`
}
