package service

import (
	"crypto/rand"
	"math/big"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// Алфавит без похожих символов: нет 0/o, 1/l/i.
// Только строчные буквы и цифры — ученикам проще вводить с телефона.
const passwordAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

const (
	GeneratedPasswordLen = 6
	MinPasswordLen       = 6
	maxPasswordBytes     = 72 // ограничение bcrypt
)

var ErrPasswordTooShort = UserError("пароль должен быть не короче 6 символов")
var ErrPasswordTooLong = UserError("пароль слишком длинный")

// GeneratePassword создаёт случайный пароль из passwordAlphabet.
func GeneratePassword() string {
	return randomString(passwordAlphabet, GeneratedPasswordLen)
}

func randomString(alphabet string, n int) string {
	max := big.NewInt(int64(len(alphabet)))
	b := make([]byte, n)
	for i := range b {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err) // crypto/rand не падает на поддерживаемых платформах
		}
		b[i] = alphabet[idx.Int64()]
	}
	return string(b)
}

// ValidatePassword проверяет пароль, который задаёт человек (а не генератор).
func ValidatePassword(p string) error {
	if utf8.RuneCountInString(p) < MinPasswordLen {
		return ErrPasswordTooShort
	}
	if len(p) > maxPasswordBytes {
		return ErrPasswordTooLong
	}
	return nil
}

func HashPassword(p string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(h), err
}

func CheckPassword(hash, p string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil
}
