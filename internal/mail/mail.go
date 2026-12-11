// Package mail отправляет письма через SMTP (используется для бэкапов).
//
// Только зашифрованное соединение: порт 465 — сразу TLS, любой другой (обычно 587) — STARTTLS.
// Пароль по открытому каналу не уходит никогда.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"bmath/internal/config"
)

type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

type Message struct {
	To         []string
	Subject    string
	Body       string // обычный текст
	Attachment *Attachment
}

const timeout = 60 * time.Second

// Send отправляет письмо. ctx ограничивает только установку соединения; на весь обмен — timeout.
func Send(ctx context.Context, c config.SMTP, m Message) error {
	if c.Host == "" {
		return errors.New("почта не настроена (SMTP_HOST)")
	}
	if len(m.To) == 0 {
		return errors.New("нет получателей")
	}
	raw, err := Build(c.From, m, time.Now())
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	tlsCfg := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	d := &net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	if c.Port == 465 {
		conn, err = (&tls.Dialer{NetDialer: d, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("подключение к %s: %w", addr, err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))

	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("SMTP: %w", err)
	}
	defer cl.Close()
	if c.Port != 465 {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return errors.New("SMTP-сервер не поддерживает STARTTLS — используйте порт 465 или 587")
		}
		if err := cl.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if c.User != "" {
		if err := cl.Auth(smtp.PlainAuth("", c.User, c.Password, c.Host)); err != nil {
			return fmt.Errorf("вход в почту (проверьте SMTP_USER и SMTP_PASSWORD): %w", err)
		}
	}
	if err := cl.Mail(c.From); err != nil {
		return fmt.Errorf("отправитель %s: %w", c.From, err)
	}
	for _, to := range m.To {
		if err := cl.Rcpt(to); err != nil {
			return fmt.Errorf("получатель %s: %w", to, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

// Build собирает письмо в формате MIME: текст + необязательное вложение.
func Build(from string, m Message, now time.Time) ([]byte, error) {
	for _, s := range append([]string{from}, m.To...) {
		if strings.ContainsAny(s, "\r\n<>,") || !strings.Contains(s, "@") {
			return nil, fmt.Errorf("неверный адрес почты %q", s)
		}
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	var head bytes.Buffer
	hdr := func(k, v string) { fmt.Fprintf(&head, "%s: %s\r\n", k, v) }
	hdr("From", mime.QEncoding.Encode("utf-8", "BMath")+" <"+from+">")
	hdr("To", strings.Join(m.To, ", "))
	hdr("Subject", mime.BEncoding.Encode("utf-8", oneLine(m.Subject)))
	hdr("Date", now.Format(time.RFC1123Z))
	hdr("Message-ID", "<"+randomID()+"@bmath>")
	hdr("MIME-Version", "1.0")
	hdr("Content-Type", `multipart/mixed; boundary="`+mw.Boundary()+`"`)
	head.WriteString("\r\n")

	text, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/plain; charset=utf-8"},
		"Content-Transfer-Encoding": {"base64"},
	})
	if err != nil {
		return nil, err
	}
	writeBase64(text, []byte(m.Body))

	if a := m.Attachment; a != nil {
		name := mime.BEncoding.Encode("utf-8", oneLine(a.Name))
		part, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {a.ContentType + `; name="` + name + `"`},
			"Content-Disposition":       {`attachment; filename="` + name + `"`},
			"Content-Transfer-Encoding": {"base64"},
		})
		if err != nil {
			return nil, err
		}
		writeBase64(part, a.Data)
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	return append(head.Bytes(), body.Bytes()...), nil
}

// writeBase64 пишет base64 строками по 76 символов (требование MIME).
func writeBase64(w interface{ Write([]byte) (int, error) }, data []byte) {
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 76 {
		w.Write([]byte(enc[:76] + "\r\n"))
		enc = enc[76:]
	}
	w.Write([]byte(enc + "\r\n"))
}

func oneLine(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }

func randomID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
