// Package answer нормализует и сравнивает ответы учеников с правильными.
package answer

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type Type string

const (
	Number Type = "number"
	Text   Type = "text"
)

func (t Type) Valid() bool { return t == Number || t == Text }

// Допуск при сравнении чисел.
const epsilon = 1e-9

var decimalRe = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)$`)

// Normalize — общая нормализация: убрать все пробелы, запятую заменить на точку,
// типографские минусы привести к обычному.
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			continue
		case r == ',':
			b.WriteRune('.')
		case r == '−' || r == '–' || r == '—': // U+2212, en dash, em dash
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormalizeText — для текстовых ответов: Normalize + нижний регистр + ё→е.
func NormalizeText(s string) string {
	s = strings.ToLower(Normalize(s))
	return strings.ReplaceAll(s, "ё", "е")
}

// ParseNumber разбирает десятичную (2.5, 2,5, ,75, -2) или обыкновенную (3/4, -6/8) дробь.
func ParseNumber(s string) (float64, bool) {
	s = Normalize(s)
	if num, den, ok := strings.Cut(s, "/"); ok {
		n, ok1 := parseDecimal(num)
		d, ok2 := parseDecimal(den)
		if !ok1 || !ok2 || d == 0 {
			return 0, false
		}
		return n / d, true
	}
	return parseDecimal(s)
}

func parseDecimal(s string) (float64, bool) {
	if !decimalRe.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func numbersEqual(a, b float64) bool {
	return math.Abs(a-b) <= epsilon*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// Check сравнивает ответ ученика со списком допустимых ответов.
func Check(t Type, input string, answers []string) bool {
	switch t {
	case Number:
		v, ok := ParseNumber(input)
		if !ok {
			return false
		}
		for _, a := range answers {
			if want, ok := ParseNumber(a); ok && numbersEqual(v, want) {
				return true
			}
		}
	case Text:
		got := NormalizeText(input)
		if got == "" {
			return false
		}
		for _, a := range answers {
			if NormalizeText(a) == got {
				return true
			}
		}
	}
	return false
}
