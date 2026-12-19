package infra

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSMTPMailerRefusesServerWithoutSTARTTLS(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = fmt.Fprint(conn, "220 local test SMTP\r\n")
		_, _ = bufio.NewReader(conn).ReadString('\n')
		_, _ = fmt.Fprint(conn, "250-local.test\r\n250 SIZE 1024\r\n")
	}()

	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	mailer := NewSMTPMailer(SMTPConfig{
		Host:      host,
		Port:      port,
		From:      "accounts@example.com",
		PublicURL: "https://payments.example.com",
	})

	err = mailer.SendVerification(context.Background(), "ada@example.com", "token")
	if err == nil || !strings.Contains(err.Error(), "does not advertise STARTTLS") {
		t.Fatalf("SendVerification error = %v, want STARTTLS refusal", err)
	}
	<-serverDone
}

func TestSMTPMailerBuildsEncodedActionURL(t *testing.T) {
	mailer := NewSMTPMailer(SMTPConfig{PublicURL: "https://payments.example.com/console/"})

	link, err := mailer.actionURL("/verify-email", "token+/=")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/console/verify-email" || parsed.Query().Get("token") != "token+/=" {
		t.Fatalf("action URL = %q", link)
	}
}
