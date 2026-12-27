package infra

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var errSMTPNotConfigured = errors.New("SMTP email delivery is not configured")

type SMTPConfig struct {
	Host          string
	Port          int
	Username      string
	Password      string
	From          string
	PublicURL     string
	AllowInsecure bool
}

type SMTPMailer struct {
	config SMTPConfig
}

func NewSMTPMailer(config SMTPConfig) *SMTPMailer {
	return &SMTPMailer{config: config}
}

func (m *SMTPMailer) SendVerification(ctx context.Context, recipient, token string) error {
	link, err := m.actionURL("/verify-email", token)
	if err != nil {
		return err
	}
	body := "Confirme seu e-mail para ativar sua conta Flowstate:\r\n\r\n" + link + "\r\n\r\nEste link expira em 24 horas.\r\n"
	return m.send(ctx, recipient, "Confirme seu e-mail — Flowstate", body)
}

func (m *SMTPMailer) SendPasswordReset(ctx context.Context, recipient, token string) error {
	link, err := m.actionURL("/reset-password", token)
	if err != nil {
		return err
	}
	body := "Use este link para redefinir sua senha Flowstate:\r\n\r\n" + link + "\r\n\r\nEste link expira em 30 minutos. Se você não solicitou a redefinição, ignore esta mensagem.\r\n"
	return m.send(ctx, recipient, "Redefinição de senha — Flowstate", body)
}

func (m *SMTPMailer) SendWorkspaceInvitation(ctx context.Context, recipient, token, role string) error {
	link, err := m.actionURL("/accept-invitation", token)
	if err != nil {
		return err
	}
	parsed, err := url.Parse(link)
	if err != nil {
		return fmt.Errorf("build workspace invitation link: %w", err)
	}
	query := parsed.Query()
	query.Set("email", recipient)
	parsed.RawQuery = query.Encode()
	body := "Voce recebeu um convite para participar de um workspace Flowstate com o papel " + role + ".\r\n\r\n" +
		"Se ainda nao possui uma conta, crie uma conta com este mesmo e-mail e confirme o endereco. Depois, abra este link novamente para aceitar o convite:\r\n\r\n" +
		parsed.String() + "\r\n\r\nEste convite expira em 7 dias.\r\n"
	return m.send(ctx, recipient, "Convite para workspace Flowstate", body)
}

func (m *SMTPMailer) actionURL(path, token string) (string, error) {
	if m.config.PublicURL == "" {
		return "", errSMTPNotConfigured
	}
	parsed, err := url.Parse(strings.TrimRight(m.config.PublicURL, "/"))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid AUTH_PUBLIC_URL")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + path
	query := parsed.Query()
	query.Set("token", token)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (m *SMTPMailer) send(ctx context.Context, recipient, subject, body string) error {
	if m.config.Host == "" || m.config.Port < 1 || m.config.From == "" {
		return errSMTPNotConfigured
	}
	from, err := mail.ParseAddress(m.config.From)
	if err != nil || from.Address != m.config.From {
		return fmt.Errorf("invalid AUTH_SMTP_FROM")
	}
	to, err := mail.ParseAddress(recipient)
	if err != nil || to.Address != recipient {
		return fmt.Errorf("invalid email recipient")
	}
	if (m.config.Username == "") != (m.config.Password == "") {
		return fmt.Errorf("AUTH_SMTP_USERNAME and AUTH_SMTP_PASSWORD must be set together")
	}

	address := net.JoinHostPort(m.config.Host, strconv.Itoa(m.config.Port))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("connect to SMTP server: %w", err)
	}
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		_ = conn.Close()
		return fmt.Errorf("set SMTP deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, m.config.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("start SMTP client: %w", err)
	}
	defer client.Close()

	if !m.config.AllowInsecure {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("SMTP server does not advertise STARTTLS")
		}
		if err := client.StartTLS(&tls.Config{ServerName: m.config.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("start SMTP TLS: %w", err)
		}
	}
	if m.config.Username != "" {
		auth := smtp.PlainAuth("", m.config.Username, m.config.Password, m.config.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("authenticate with SMTP server: %w", err)
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return fmt.Errorf("set SMTP sender: %w", err)
	}
	if err := client.Rcpt(to.Address); err != nil {
		return fmt.Errorf("set SMTP recipient: %w", err)
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("start SMTP message: %w", err)
	}
	message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", from.String(), to.String(), mime.QEncoding.Encode("UTF-8", subject), body)
	if _, err := writer.Write([]byte(message)); err != nil {
		_ = writer.Close()
		return fmt.Errorf("write SMTP message: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("finish SMTP message: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("close SMTP session: %w", err)
	}
	return nil
}
