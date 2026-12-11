package models

import (
	"testing"
	"time"
)

func TestNextStreak(t *testing.T) {
	const today, yesterday = "2026-12-09", "2026-12-08"
	cases := []struct {
		prevDay string
		prev    int
		want    int
	}{
		{"", 0, 1},            // первая задача в жизни
		{today, 3, 3},         // сегодня уже решал — без изменений
		{today, 0, 1},         // на всякий случай: не бывает 0 при решённом сегодня
		{yesterday, 3, 4},     // вчера решал — продлили
		{"2026-12-07", 10, 1}, // пропустил день — заново
		{"2025-12-09", 5, 1},  // тот же день год назад
	}
	for _, c := range cases {
		if got := NextStreak(c.prevDay, c.prev, today, yesterday); got != c.want {
			t.Errorf("NextStreak(%q, %d) = %d, want %d", c.prevDay, c.prev, got, c.want)
		}
	}
}

func TestStreakOn(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	// 00:30 по местному времени 1 января — по UTC это ещё 31 декабря, но день считается по школе
	now := time.Date(2027, 1, 1, 0, 30, 0, 0, loc)
	cases := []struct {
		day  string
		days int
		done bool
	}{
		{"2027-01-01", 4, true},
		{"2026-12-31", 4, false}, // вчера — серия жива, сегодня ещё можно продлить
		{"2026-12-30", 0, false}, // пропущен день — серии нет
		{"", 0, false},
	}
	for _, c := range cases {
		u := User{Streak: 4, StreakDay: c.day}
		days, done := u.StreakOn(now)
		if days != c.days || done != c.done {
			t.Errorf("StreakDay %q: (%d, %v), want (%d, %v)", c.day, days, done, c.days, c.done)
		}
	}
}
