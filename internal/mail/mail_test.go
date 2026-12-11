package mail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

// Письмо собирается так, что обычный почтовый парсер достаёт из него тему, текст и вложение без искажений.
func TestBuildRoundTrip(t *testing.T) {
	data := bytes.Repeat([]byte{0x1f, 0x8b, 0, 1, 2, 3, 250}, 1000) // «бинарное» вложение
	raw, err := Build("bot@example.com", Message{
		To:         []string{"teacher@example.com", "copy@example.com"},
		Subject:    "Бэкап BMath\r\nBcc: evil@example.com",
		Body:       "Привет! Бэкап во вложении.",
		Attachment: &Attachment{Name: "bmath-backup-2026-12-09.json.gz", ContentType: "application/gzip", Data: data},
	}, time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Error("перевод строки в теме дал внедрить заголовок")
	}
	dec := new(mime.WordDecoder)
	subj, err := dec.DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || !strings.HasPrefix(subj, "Бэкап BMath") {
		t.Errorf("тема: %q, %v", subj, err)
	}
	if to := msg.Header.Get("To"); to != "teacher@example.com, copy@example.com" {
		t.Errorf("To: %q", to)
	}

	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	read := func() (*multipart.Part, []byte) {
		p, err := mr.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
		return p, b
	}
	_, text := read()
	if string(text) != "Привет! Бэкап во вложении." {
		t.Errorf("текст: %q", text)
	}
	p, att := read()
	if !bytes.Equal(att, data) {
		t.Error("вложение искажено")
	}
	if name, _ := dec.DecodeHeader(p.FileName()); name != "bmath-backup-2026-12-09.json.gz" {
		t.Errorf("имя вложения: %q", name)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatal("строка длиннее 998 символов — нарушение RFC 5322")
		}
	}
}

func TestBuildRejectsBadAddress(t *testing.T) {
	for _, to := range []string{"no-at-sign", "a@b.c\r\nBcc: x@y.z", "Имя <a@b.c>"} {
		if _, err := Build("bot@example.com", Message{To: []string{to}}, time.Now()); err == nil {
			t.Errorf("%q: адрес должен быть отклонён", to)
		}
	}
}
