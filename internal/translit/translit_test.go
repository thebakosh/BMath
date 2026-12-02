package translit

import "testing"

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Аружан":      "aruzhan",
		"Щукин":       "shchukin",
		"Юлия":        "yuliya",
		"Артём":       "artem",
		"Ләззат":      "lazzat",
		"Айгерім":     "aygerim",
		"Нұрсұлтан":   "nursultan",
		"Ғалым":       "galym",
		"Өмірбек":     "omirbek",
		"Үміт":        "umit",
		"Қанат":       "kanat",
		"Һ":           "h",
		"Анна-Мария":  "annamariya",
		"Объект":      "obekt",
		"  John  ":    "john",
		"Мария2":      "mariya2",
		"!!!":         "",
		"Цой Хван":    "tsoykhvan",
		"Эльвира":     "elvira",
		"Ыбырай":      "ybyray",
		"Mixed Ткань": "mixedtkan",
		"ЖАНЕЛЬ":      "zhanel",
		"Сәкен":       "saken",
		"Ерасыл":      "erasyl",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoginBase(t *testing.T) {
	cases := []struct{ first, last, want string }{
		{"Аружан", "Кенжебаева", "aruzhan.k"},
		{"Иван", "Щукин", "ivan.s"},
		{"Ерлан", "", "erlan"},
		{"", "Петров", "petrov"},
		{"", "", ""},
		{"Әлия", "Өмірова", "aliya.o"},
		{"Тимур", "!!!", "timur"},
	}
	for _, c := range cases {
		if got := LoginBase(c.first, c.last); got != c.want {
			t.Errorf("LoginBase(%q, %q) = %q, want %q", c.first, c.last, got, c.want)
		}
	}
}
