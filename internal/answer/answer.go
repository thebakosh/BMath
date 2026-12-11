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

var (
	spacesRe   = regexp.MustCompile(`\s+`)
	slashRe    = regexp.MustCompile(` ?/ ?`)
	signRe     = regexp.MustCompile(`^([+-]) `)
	variableRe = regexp.MustCompile(`^[a-zA-Zа-яА-ЯёЁ] ?= ?`)          // «x = 4», «у=-2»
	mixedRe    = regexp.MustCompile(`^([+-]?)(\d+) (\d+)/(\d+)$`)      // «1 1/2», «-2 3/4»
	thousandRe = regexp.MustCompile(`^[+-]?\d{1,3}( \d{3})+(\.\d*)?$`) // «1 000», «12 345,5»
)

// prepareNumber приводит запись числа к виду, где пробелы остались только значимые:
// запятая → точка, типографские минусы → «-», пробелы схлопнуты, вокруг «/» и после знака убраны,
// префикс «x =» отброшен.
func prepareNumber(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case r == ',':
			b.WriteRune('.')
		case r == '−' || r == '–' || r == '—':
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	s = strings.TrimSpace(spacesRe.ReplaceAllString(b.String(), " "))
	s = variableRe.ReplaceAllString(s, "")
	s = slashRe.ReplaceAllString(s, "/")
	return signRe.ReplaceAllString(s, "$1")
}

// ParseNumber разбирает число в школьной записи:
//
//	десятичная дробь: 2.5, 2,5, ,75, -2, −2
//	обыкновенная:     3/4, -6/8, 1,5/3
//	смешанная:        1 1/2 (= 1,5), -2 3/4 (= -2,75)
//	с разрядами:      1 000, 12 345,5
//	ответ уравнения:  x = 4
//
// Пробел внутри числа допустим только как разделитель разрядов или в смешанной дроби:
// «1 5» — не число (раньше это молча превращалось в 15).
func ParseNumber(s string) (float64, bool) {
	s = prepareNumber(s)
	if m := mixedRe.FindStringSubmatch(s); m != nil {
		whole, _ := strconv.ParseFloat(m[2], 64)
		num, _ := strconv.ParseFloat(m[3], 64)
		den, _ := strconv.ParseFloat(m[4], 64)
		if den == 0 {
			return 0, false
		}
		v := whole + num/den
		if m[1] == "-" {
			v = -v
		}
		return v, !math.IsInf(v, 0)
	}
	if strings.Contains(s, " ") {
		if !thousandRe.MatchString(s) {
			return 0, false
		}
		s = strings.ReplaceAll(s, " ", "")
	}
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

// IsNumber — похоже ли введённое на число (для подсказки «введи число» вместо «неверно»).
func IsNumber(s string) bool {
	_, ok := ParseNumber(s)
	return ok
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
