package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/avatar"
	"bmath/internal/models"
	"bmath/internal/repo"
)

const (
	NicknameMin = 2
	NicknameMax = 20
)

var (
	ErrNicknameLength = UserError("никнейм — от 2 до 20 символов")
	ErrNicknameChars  = UserError("в никнейме можно использовать буквы, цифры, пробел и знаки _ - .")
	ErrNicknameLetter = UserError("в никнейме должна быть хотя бы одна буква или цифра")
	ErrAvatarTooOften = UserError("аватар можно менять не чаще раза в 10 секунд — попробуй чуть позже")
)

// Profile — то, что ученик меняет у себя сам: никнейм и аватар.
type Profile struct {
	users    *repo.Users
	throttle *Throttle
}

func NewProfile(users *repo.Users) *Profile {
	return &Profile{users: users, throttle: NewThrottle(10 * time.Second)}
}

// NormalizeNickname убирает лишние пробелы и проверяет никнейм. "" — никнейм убран.
func NormalizeNickname(raw string) (string, error) {
	nick := strings.Join(strings.Fields(raw), " ")
	if nick == "" {
		return "", nil
	}
	if n := utf8.RuneCountInString(nick); n < NicknameMin || n > NicknameMax {
		return "", ErrNicknameLength
	}
	hasAlnum := false
	for _, r := range nick {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			hasAlnum = true
		case r == ' ' || r == '_' || r == '-' || r == '.':
		default: // эмодзи, невидимые и «комбинируемые» символы, знаки, похожие на разметку
			return "", ErrNicknameChars
		}
	}
	if !hasAlnum {
		return "", ErrNicknameLetter
	}
	return nick, nil
}

// SetNickname сохраняет никнейм (пустой — убрать) и возвращает итоговое значение.
func (p *Profile) SetNickname(ctx context.Context, userID bson.ObjectID, raw string) (string, error) {
	nick, err := NormalizeNickname(raw)
	if err != nil {
		return "", err
	}
	return nick, p.users.SetNickname(ctx, userID, nick)
}

// SetAvatar проверяет картинку, приводит её к JPEG 256×256 и сохраняет.
func (p *Profile) SetAvatar(ctx context.Context, userID bson.ObjectID, data []byte) error {
	if !p.throttle.Allow(userID.Hex()) {
		return ErrAvatarTooOften
	}
	img, err := avatar.Process(data)
	if err != nil {
		for _, e := range []error{avatar.ErrTooLarge, avatar.ErrFormat, avatar.ErrPixels, avatar.ErrTiny} {
			if errors.Is(err, e) {
				return UserError(e.Error())
			}
		}
		return err
	}
	_, err = p.users.PutAvatar(ctx, userID, img)
	return err
}

func (p *Profile) DeleteAvatar(ctx context.Context, userID bson.ObjectID) error {
	return p.users.DeleteAvatar(ctx, userID)
}

func (p *Profile) Avatar(ctx context.Context, userID bson.ObjectID) (*models.Avatar, error) {
	return p.users.Avatar(ctx, userID)
}
