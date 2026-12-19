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

func TestSMTPMailerUsesPlaintextOnlyWhenExplicitlyAllowed(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverResult := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverResult <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(conn)
		writer := bufio.NewWriter(conn)
		writeReply := func(reply string) error {
			if _, err := fmt.Fprint(writer, reply); err != nil {
				return err
			}
			return writer.Flush()
		}
		if err := writeReply("220 local test SMTP\r\n"); err != nil {
			serverResult <- err
			return
		}
		readCommand := func() (string, error) {
			line, err := reader.ReadString('\n')
			return strings.TrimSpace(line), err
		}
		if _, err := readCommand(); err != nil {
			serverResult <- err
			return
		}
		if err := writeReply("250-local.test\r\n250 SIZE 1024\r\n"); err != nil {
			serverResult <- err
			return
		}
		for _, expected := range []string{"MAIL FROM:", "RCPT TO:"} {
			command, err := readCommand()
			if err != nil {
				serverResult <- err
				return
			}
			if !strings.HasPrefix(command, expected) {
				serverResult <- fmt.Errorf("command %q does not start with %q", command, expected)
				return
			}
			if err := writeReply("250 OK\r\n"); err != nil {
				serverResult <- err
				return
			}
		}
		command, err := readCommand()
		if err != nil || command != "DATA" {
			serverResult <- fmt.Errorf("DATA command = %q, err = %v", command, err)
			return
		}
		if err := writeReply("354 send message\r\n"); err != nil {
			serverResult <- err
			return
		}
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				serverResult <- err
				return
			}
			if strings.TrimSpace(line) == "." {
				break
			}
		}
		if err := writeReply("250 queued\r\n"); err != nil {
			serverResult <- err
			return
		}
		command, err = readCommand()
		if err != nil || command != "QUIT" {
			serverResult <- fmt.Errorf("QUIT command = %q, err = %v", command, err)
			return
		}
		serverResult <- writeReply("221 bye\r\n")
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
		Host:          host,
		Port:          port,
		From:          "accounts@example.com",
		PublicURL:     "http://localhost:3001",
		AllowInsecure: true,
	})
	if err := mailer.SendVerification(context.Background(), "ada@example.com", "token"); err != nil {
		t.Fatalf("SendVerification() error = %v", err)
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("SMTP test server: %v", err)
	}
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
