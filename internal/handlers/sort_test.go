package handlers

import (
	"net/url"
	"testing"
)

func TestSortLink(t *testing.T) {
	link := templateFuncs(nil)["sortLink"].(func(url.Values, string, string) string)
	q := url.Values{"group": {"g1"}, "sort": {"name"}, "dir": {"asc"}}
	if got := link(q, "name", "asc"); got != "?dir=desc&group=g1&sort=name" {
		t.Errorf("повторный клик: %s", got)
	}
	if got := link(q, "coins", "desc"); got != "?dir=desc&group=g1&sort=coins" {
		t.Errorf("новый столбец: %s", got)
	}
	if q.Get("dir") != "asc" {
		t.Error("исходные параметры не должны меняться")
	}
}

func TestReadSort(t *testing.T) {
	allowed := map[string]bool{"name": true, "coins": true}
	q := url.Values{"sort": {"evil"}, "dir": {"desc"}}
	if key, desc := readSort(q, allowed, "name", "asc"); key != "name" || desc {
		t.Errorf("неизвестный ключ: %s %v", key, desc)
	}
	q = url.Values{"sort": {"coins"}, "dir": {"x"}}
	if key, desc := readSort(q, allowed, "name", "desc"); key != "coins" || !desc {
		t.Errorf("кривое направление: %s %v", key, desc)
	}
}

func TestCompareGroupNames(t *testing.T) {
	if compareGroupNames("6А", "10А") >= 0 || compareGroupNames("6Б", "6А") <= 0 || compareGroupNames("", "5А") >= 0 {
		t.Error("6А < 10А, 6А < 6Б, без группы — первой")
	}
}
