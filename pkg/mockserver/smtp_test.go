package main

import (
	"net"
	"net/smtp"
	"testing"
	"time"
)

func TestSMTPSink(t *testing.T) {
	m := newTestMock(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	go func() { _ = m.serveSMTP(addr) }()

	var sendErr error

	for range 50 {
		msg := "Subject: =?utf-8?q?Gr=C3=BC=C3=9Fe?=\r\nContent-Type: text/plain\r\n\r\nHello\r\n.dot line\r\n"

		sendErr = smtp.SendMail(addr, smtp.PlainAuth("", "u", "p", "127.0.0.1"), "a@example.org", []string{"b@example.org"}, []byte(msg))
		if sendErr == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if sendErr != nil {
		t.Fatal(sendErr)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.msgs) != 1 || m.msgs[0].Title != "Grüße" || m.msgs[0].Text != "Hello\r\n.dot line" {
		t.Fatalf("messages = %+v", m.msgs)
	}
}
