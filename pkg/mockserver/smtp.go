package main

import (
	"bufio"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"time"
)

// serveSMTP is a mail sink for the sendmail notification (smtp_server
// 127.0.0.1, smtp_port as -smtp): it takes every mail, without TLS, and
// records subject and text. AUTH PLAIN/LOGIN accepts any credentials (Go's
// PlainAuth sends them unencrypted to 127.0.0.1 only).
func (m *mock) serveSMTP(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	log.Printf("smtp sink on %s", addr)

	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}

		go m.smtpSession(c)
	}
}

func (m *mock) smtpSession(c net.Conn) {
	defer c.Close()

	_ = c.SetDeadline(time.Now().Add(2 * time.Minute))

	r := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }

	say("220 mock.smtp ESMTP go_media_downloader mock")

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}

		cmd := strings.ToUpper(strings.TrimSpace(line))

		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-mock.smtp")
			say("250-AUTH PLAIN LOGIN")
			say("250-8BITMIME")
			say("250 SIZE 52428800")
		case strings.HasPrefix(cmd, "HELO"):
			say("250 mock.smtp")
		case strings.HasPrefix(cmd, "AUTH LOGIN"):
			say("334 VXNlcm5hbWU6")
			_, _ = r.ReadString('\n')
			say("334 UGFzc3dvcmQ6")
			_, _ = r.ReadString('\n')
			say("235 2.7.0 Authentication successful")
		case strings.HasPrefix(cmd, "AUTH"):
			say("235 2.7.0 Authentication successful")
		case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"), strings.HasPrefix(cmd, "RSET"),
			strings.HasPrefix(cmd, "NOOP"):
			say("250 OK")
		case cmd == "DATA":
			say("354 End data with <CR><LF>.<CR><LF>")

			var b strings.Builder

			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}

				if strings.TrimRight(l, "\r\n") == "." {
					break
				}

				b.WriteString(strings.TrimPrefix(l, "."))
			}

			subject, text := parseMail(b.String())
			m.notify("sendmail", subject, text)
			say("250 OK queued")
		case cmd == "QUIT":
			say("221 Bye")

			return
		default:
			say("502 Command not implemented")
		}
	}
}

// parseMail is the subject and the plain text of a mail.
func parseMail(raw string) (string, string) {
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		return "", raw
	}

	dec := new(mime.WordDecoder)

	subject, err := dec.DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		subject = msg.Header.Get("Subject")
	}

	mediaType, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(msg.Body, params["boundary"])

		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}

			if strings.HasPrefix(p.Header.Get("Content-Type"), "text/plain") {
				b, _ := io.ReadAll(p)

				return subject, strings.TrimSpace(string(b))
			}
		}
	}

	b, _ := io.ReadAll(msg.Body)

	return subject, strings.TrimSpace(string(b))
}
