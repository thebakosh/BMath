package answer

import "testing"

func TestParseNumber(t *testing.T) {
	ok := map[string]float64{
		"0.75": 0.75, "0,75": 0.75, ",75": 0.75, ".75": 0.75, "3/4": 0.75, "6/8": 0.75,
		" 3 / 4 ": 0.75, "-2": -2, "−2": -2, "–2": -2, "+5": 5, "1 000": 1000,
		"-3/4": -0.75, "3/-4": -0.75, "2.": 2, "0": 0, "1,5/3": 0.5, "10": 10,
		"1 1/2": 1.5, "-2 3/4": -2.75, "2  1 / 4": 2.25, "12 345,5": 12345.5, "1 000 000": 1e6,
		"x = 4": 4, "x=-3": -3, "у = 2,5": 2.5, "X=1/2": 0.5, "− 2": -2, "- 1 1/2": -1.5,
	}
	for in, want := range ok {
		got, valid := ParseNumber(in)
		if !valid || !numbersEqual(got, want) {
			t.Errorf("ParseNumber(%q) = %v, %v; want %v", in, got, valid, want)
		}
	}
	bad := []string{"", "abc", "1/0", "1/2/3", "Inf", "NaN", "0x10", "1e5", "1_000", "--2", ".", "/", "3/", "/4", "2,5,1",
		"1 5", "12 34", "1 1/0", "1 1/2/3", "x = ", "xy = 4", "2 x", "1 000,5 1", "25%", "5 см"}
	for _, in := range bad {
		if v, valid := ParseNumber(in); valid {
			t.Errorf("ParseNumber(%q) = %v, ожидалась ошибка", in, v)
		}
	}
}

func TestCheckNumber(t *testing.T) {
	answers := []string{"0.75"}
	for _, in := range []string{"0.75", "0,75", ",75", "3/4", "6/8", " 0.750 "} {
		if !Check(Number, in, answers) {
			t.Errorf("%q должен быть верным", in)
		}
	}
	for _, in := range []string{"0.7", "3/5", "", "три четверти", "0.7500001"} {
		if Check(Number, in, answers) {
			t.Errorf("%q должен быть неверным", in)
		}
	}
	if !Check(Number, "−2", []string{"-2"}) {
		t.Error("длинный минус должен приниматься")
	}
	if !Check(Number, "0.5", []string{"1/2", "0.5"}) || !Check(Number, "2/4", []string{"0,5"}) {
		t.Error("несколько форм одного ответа")
	}
	if !Check(Number, "0.1", []string{"1/10"}) || !Check(Number, "0.3", []string{"0.1+0.2", "3/10"}) {
		t.Error("сравнение с допуском")
	}
	// смешанная дробь — это 1,5, а не 11/2
	if !Check(Number, "1 1/2", []string{"3/2"}) || Check(Number, "1 1/2", []string{"5,5"}) {
		t.Error("смешанная дробь")
	}
	if !Check(Number, "x = -3", []string{"-3"}) {
		t.Error("ответ уравнения в виде x = -3")
	}
	if !Check(Number, "1000000.0000001", []string{"1000000"}) {
		t.Error("относительный допуск для больших чисел")
	}
}

func TestCheckText(t *testing.T) {
	answers := []string{"Корень", "решение"}
	for _, in := range []string{"корень", "КОРЕНЬ", " корень ", "Решение"} {
		if !Check(Text, in, answers) {
			t.Errorf("%q должен быть верным", in)
		}
	}
	if !Check(Text, "ёлка", []string{"елка"}) || !Check(Text, "елка", []string{"Ёлка"}) {
		t.Error("ё и е должны совпадать")
	}
	if !Check(Text, "x = 5", []string{"x=5"}) {
		t.Error("пробелы внутри должны убираться")
	}
	if Check(Text, "", []string{""}) || Check(Text, "корни", answers) {
		t.Error("пустой и неверный ответ")
	}
}
