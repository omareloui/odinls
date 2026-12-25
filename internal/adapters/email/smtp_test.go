package email

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/phryx/internal/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildMessage(t *testing.T) {
	from := &mail.Address{Name: "Phryx", Address: "hello@phryx.test"}
	to := []*mail.Address{{Address: "a@example.com"}, {Address: "b@example.com"}}
	raw, err := buildMessage(from, to, interfaces.Message{
		Subject: "Order ABCD-1234 placed ✓\r\nBcc: evil@example.com",
		Text:    "Hello",
		HTML:    "<p>Hello</p>",
	}, time.Now())
	require.NoError(t, err)

	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	require.NoError(t, err)
	assert.Empty(t, msg.Header.Get("Bcc"), "subject can't inject headers")
	assert.Equal(t, `"Phryx" <hello@phryx.test>`, msg.Header.Get("From"))
	assert.Equal(t, "<a@example.com>, <b@example.com>", msg.Header.Get("To"))

	subj, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(subj, "Order ABCD-1234 placed ✓"))

	mt, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	require.NoError(t, err)
	assert.Equal(t, "multipart/alternative", mt)

	mr := multipart.NewReader(msg.Body, params["boundary"])
	var types, bodies []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		b, _ := io.ReadAll(p)
		types = append(types, p.Header.Get("Content-Type"))
		bodies = append(bodies, string(b))
	}
	assert.Equal(t, []string{"text/plain; charset=utf-8", "text/html; charset=utf-8"}, types)
	assert.Equal(t, []string{"Hello", "<p>Hello</p>"}, bodies)
}

func TestNewSMTPValidates(t *testing.T) {
	_, err := NewSMTP(SMTPConfig{From: "a@b.c"})
	assert.Error(t, err)
	_, err = NewSMTP(SMTPConfig{Host: "smtp", From: "not an address"})
	assert.Error(t, err)
}

func TestNotifyRejectsBadRecipients(t *testing.T) {
	s, err := NewSMTP(SMTPConfig{Host: "127.0.0.1", Port: 1, From: "a@b.c"})
	require.NoError(t, err)
	assert.Error(t, s.Notify(context.Background(), interfaces.Message{}))
	assert.Error(t, s.Notify(context.Background(), interfaces.Message{To: []string{"x\r\nRCPT TO:<y@z>"}}))
}

// fakeSMTP is a minimal SMTP server that records one message.
func fakeSMTP(t *testing.T) (port int, got chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		write := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		write("220 fake ESMTP")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					got <- data.String()
					write("250 OK")
					continue
				}
				data.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"):
				write("250-fake")
				write("250 8BITMIME")
			case strings.HasPrefix(cmd, "DATA"):
				inData = true
				write("354 go on")
			case strings.HasPrefix(cmd, "QUIT"):
				write("221 bye")
				return
			default:
				write("250 OK")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
}

func TestNotifyOverSMTP(t *testing.T) {
	port, got := fakeSMTP(t)
	s, err := NewSMTP(SMTPConfig{Host: "127.0.0.1", Port: port, From: "Phryx <hello@phryx.test>", Timeout: 5 * time.Second})
	require.NoError(t, err)

	err = s.Notify(context.Background(), interfaces.Message{
		To: []string{"jane@example.com"}, Subject: "Hi", Text: "Hello Jane", HTML: "<p>Hello Jane</p>",
	})
	require.NoError(t, err)

	select {
	case body := <-got:
		assert.Contains(t, body, "Subject: Hi")
		assert.Contains(t, body, "Hello Jane")
	case <-time.After(5 * time.Second):
		t.Fatal("no message received")
	}
}
