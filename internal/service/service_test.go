package service

import (
	"strings"
	"testing"
	"time"
)

func TestGeneratePassword(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		p := GeneratePassword()
		if len(p) != GeneratedPasswordLen {
			t.Fatalf("длина %d, ожидалась %d", len(p), GeneratedPasswordLen)
		}
		if strings.ContainsAny(p, "0oO1lIi") {
			t.Fatalf("пароль %q содержит похожие символы", p)
		}
		seen[p] = true
	}
	if len(seen) < 190 {
		t.Fatalf("слишком много повторов: %d уникальных из 200", len(seen))
	}
}

func TestHashAndCheckPassword(t *testing.T) {
	h, err := HashPassword("abc234")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "abc234") || CheckPassword(h, "abc235") {
		t.Fatal("проверка пароля работает неверно")
	}
}

func TestValidatePassword(t *testing.T) {
	if ValidatePassword("12345") == nil {
		t.Error("короткий пароль должен отклоняться")
	}
	if ValidatePassword("пароль") != nil { // 6 символов кириллицей — ок
		t.Error("6 символов кириллицей должны приниматься")
	}
	if ValidatePassword(strings.Repeat("a", 73)) == nil {
		t.Error("слишком длинный пароль должен отклоняться")
	}
}

func TestParseBulk(t *testing.T) {
	text := bom + "Фамилия,Имя\r\n" +
		"Кенжебаева Аружан\n" +
		"\n" +
		"  Иванов   Пётр  Сергеевич \n" +
		"Сәрсенов;Нұрлан\n" +
		"\"Ли\",\"Виктор\"\n" +
		"Петрова\tАнна\n" +
		"Одиночка\n"

	lines, errs := ParseBulk(text)
	want := []BulkLine{
		{LineNo: 2, LastName: "Кенжебаева", FirstName: "Аружан"},
		{LineNo: 4, LastName: "Иванов", FirstName: "Пётр"},
		{LineNo: 5, LastName: "Сәрсенов", FirstName: "Нұрлан"},
		{LineNo: 6, LastName: "Ли", FirstName: "Виктор"},
		{LineNo: 7, LastName: "Петрова", FirstName: "Анна"},
	}
	if len(lines) != len(want) {
		t.Fatalf("распознано %d строк, ожидалось %d: %+v", len(lines), len(want), lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("строка %d: %+v, ожидалось %+v", i, lines[i], want[i])
		}
	}
	if len(errs) != 1 || errs[0].LineNo != 8 {
		t.Fatalf("ожидалась одна ошибка в строке 8, получено %+v", errs)
	}
}

func TestParseBulkLimit(t *testing.T) {
	text := strings.Repeat("Иванов Иван\n", MaxBulkStudents+1)
	_, errs := ParseBulk(text)
	if len(errs) == 0 {
		t.Fatal("превышение лимита должно давать ошибку")
	}
}

func TestLoginGuard(t *testing.T) {
	g := NewLoginGuard(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !g.Allowed("k") {
			t.Fatalf("попытка %d должна быть разрешена", i+1)
		}
		g.Fail("k")
	}
	if g.Allowed("k") {
		t.Fatal("после 3 неудач вход должен блокироваться")
	}
	if !g.Allowed("other") {
		t.Fatal("другой ключ не должен блокироваться")
	}
	g.Reset("k")
	if !g.Allowed("k") {
		t.Fatal("после Reset вход должен разрешаться")
	}
}

func TestCredStore(t *testing.T) {
	s := NewCredStore(time.Minute)
	var admin, other [12]byte
	other[0] = 1
	key := s.Put(admin, []Credentials{{Login: "a.b", Password: "xyz234"}})
	if c, ok := s.Get(admin, key); !ok || c[0].Password != "xyz234" {
		t.Fatal("свой админ должен видеть пачку")
	}
	if _, ok := s.Get(other, key); ok {
		t.Fatal("чужой админ не должен видеть пачку")
	}
}

func TestThrottle(t *testing.T) {
	now := time.Unix(1000, 0)
	th := NewThrottle(2 * time.Second)
	th.now = func() time.Time { return now }
	if !th.Allow("u:t") {
		t.Fatal("первая попытка должна проходить")
	}
	now = now.Add(1500 * time.Millisecond)
	if th.Allow("u:t") {
		t.Fatal("через 1,5 с — слишком рано")
	}
	if !th.Allow("u:other") {
		t.Fatal("другая задача не должна блокироваться")
	}
	now = now.Add(600 * time.Millisecond)
	if !th.Allow("u:t") {
		t.Fatal("через 2,1 с после первой — можно")
	}
}

func TestNormalizeNickname(t *testing.T) {
	ok := map[string]string{
		"Matrix_7":             "Matrix_7",
		"  Звезда   Мат  ":     "Звезда Мат",
		"Ая":                   "Ая",
		"x.y-z":                "x.y-z",
		"":                     "",
		"   ":                  "",
		"12345678901234567890": "12345678901234567890",
		"Ёжик":                 "Ёжик",
	}
	for in, want := range ok {
		got, err := NormalizeNickname(in)
		if err != nil || got != want {
			t.Errorf("%q → %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]error{
		"A":                     ErrNicknameLength,
		"123456789012345678901": ErrNicknameLength,
		"<script>":              ErrNicknameChars,
		"кот 😺":                 ErrNicknameChars,
		"a​b":                   ErrNicknameChars, // невидимый пробел
		"ź́":                   ErrNicknameChars, // «залго» из комбинируемых знаков
		"@admin":                ErrNicknameChars,
		"___":                   ErrNicknameLetter,
		"- -":                   ErrNicknameLetter,
	}
	for in, want := range bad {
		if _, err := NormalizeNickname(in); err != want {
			t.Errorf("%q: err = %v, want %v", in, err, want)
		}
	}
}
