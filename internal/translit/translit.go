// Package translit переводит кириллицу (русскую и казахскую) в латиницу для логинов.
package translit

import "strings"

var table = map[rune]string{
	// русский
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
	// казахский
	'ә': "a", 'ғ': "g", 'қ': "k", 'ң': "n", 'ө': "o", 'ұ': "u", 'ү': "u",
	'һ': "h", 'і': "i",
}

// Slug переводит строку в нижний регистр латиницей и оставляет только a-z и 0-9.
// «Аружан» → «aruzhan», «Ләззат» → «lazzat».
func Slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if lat, ok := table[r]; ok {
				b.WriteString(lat)
			}
		}
	}
	return b.String()
}

// LoginBase строит основу логина: «имя.первая_буква_фамилии».
// («Аружан», «Кенжебаева») → «aruzhan.k». Пустая строка, если имя не транслитерируется.
func LoginBase(firstName, lastName string) string {
	first := Slug(firstName)
	last := Slug(lastName)
	switch {
	case first == "" && last == "":
		return ""
	case first == "":
		return last
	case last == "":
		return first
	}
	return first + "." + last[:1] // Slug выдаёт только ASCII, срез по байту безопасен
}
