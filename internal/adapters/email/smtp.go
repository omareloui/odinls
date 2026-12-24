// Package email implements interfaces.Notifier: over SMTP, or by logging the
// messages when no SMTP server is configured (development).
package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/interfaces"
)

// SMTPConfig is how to reach the SMTP server.
type SMTPConfig struct {
	Host string
	// Port 465 uses implicit TLS; others (587, 25, 1025) upgrade with
	// STARTTLS when the server offers it.
	Port     int
	Username string
	Password string
	// From is the sender, e.g. "Odin Leather <hello@example.com>".
	From string
	// Timeout caps a whole delivery (default 30s).
	Timeout time.Duration
}

// SMTP sends messages through an SMTP server.
type SMTP struct {
	cfg  SMTPConfig
	from *mail.Address
}

func NewSMTP(cfg SMTPConfig) (*SMTP, error) {
	if cfg.Host == "" {
		return nil, errors.New("email: missing SMTP host")
	}
	if cfg.Port == 0 {
		cfg.Port = 587
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("email: invalid sender %q: %w", cfg.From, err)
	}
	return &SMTP{cfg: cfg, from: from}, nil
}

var _ interfaces.Notifier = (*SMTP)(nil)

func (s *SMTP) Notify(ctx context.Context, m interfaces.Message) error {
	to, err := parseRecipients(m.To)
	if err != nil {
		return err
	}
	body, err := buildMessage(s.from, to, m, time.Now())
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()

	c, err := s.dial(ctx)
	if err != nil {
		return err
	}
	defer c.Close()

	if s.cfg.Username != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("email: the SMTP server doesn't support AUTH")
		}
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
			return fmt.Errorf("email: auth: %w", err)
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return fmt.Errorf("email: MAIL FROM: %w", err)
	}
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return fmt.Errorf("email: RCPT TO %s: %w", a.Address, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("email: DATA: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("email: writing the message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("email: sending the message: %w", err)
	}
	return c.Quit()
}

// dial connects and says hello, upgrading to TLS: implicitly on port 465,
// else with STARTTLS when offered.
func (s *SMTP) dial(ctx context.Context) (*smtp.Client, error) {
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	tlsCfg := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	if s.cfg.Port == 465 {
		d := &tls.Dialer{Config: tlsCfg}
		conn, err = d.DialContext(ctx, "tcp", addr)
	} else {
		var d net.Dialer
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("email: dialing %s: %w", addr, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("email: greeting: %w", err)
	}
	if s.cfg.Port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				c.Close()
				return nil, fmt.Errorf("email: STARTTLS: %w", err)
			}
		}
	}
	return c, nil
}

func parseRecipients(to []string) ([]*mail.Address, error) {
	if len(to) == 0 {
		return nil, errors.New("email: no recipients")
	}
	addrs := make([]*mail.Address, 0, len(to))
	for _, t := range to {
		a, err := mail.ParseAddress(t)
		if err != nil {
			return nil, fmt.Errorf("email: invalid recipient %q: %w", t, err)
		}
		addrs = append(addrs, a)
	}
	return addrs, nil
}

// buildMessage renders m as a MIME message: multipart/alternative with the
// plain text first, then the HTML (the last part is the preferred one).
func buildMessage(from *mail.Address, to []*mail.Address, m interfaces.Message, now time.Time) ([]byte, error) {
	var buf bytes.Buffer

	recipients := make([]string, len(to))
	for i, a := range to {
		recipients[i] = a.String()
	}
	msgID, err := messageID(from.Address)
	if err != nil {
		return nil, err
	}

	mw := multipart.NewWriter(&buf)
	headers := []struct{ k, v string }{
		{"From", from.String()},
		{"To", strings.Join(recipients, ", ")},
		// QEncoding encodes control characters, so a subject can't inject
		// headers.
		{"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", msgID},
		{"MIME-Version", "1.0"},
		{"Content-Type", `multipart/alternative; boundary="` + mw.Boundary() + `"`},
	}
	var head bytes.Buffer
	for _, h := range headers {
		fmt.Fprintf(&head, "%s: %s\r\n", h.k, h.v)
	}
	head.WriteString("\r\n")

	parts := []struct{ ct, body string }{
		{"text/plain; charset=utf-8", m.Text},
		{"text/html; charset=utf-8", m.HTML},
	}
	for _, p := range parts {
		if p.body == "" {
			continue
		}
		pw, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.ct},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(pw)
		if _, err := qp.Write([]byte(p.body)); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	return append(head.Bytes(), buf.Bytes()...), nil
}

func messageID(from string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	domain := "localhost"
	if _, d, ok := strings.Cut(from, "@"); ok && d != "" {
		domain = d
	}
	return "<" + hex.EncodeToString(b) + "@" + domain + ">", nil
}
