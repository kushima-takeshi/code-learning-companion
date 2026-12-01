package learningrecord

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

type SMTPMailSender struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
}

type SMTPReviewMailSender struct {
	SMTPMailSender
	To string
}

func (s SMTPReviewMailSender) Send(ctx context.Context, message ReviewMail) error {
	if message.To != s.To || !singleSMTPAddress(s.To) {
		return fmt.Errorf("review email recipient must match the single configured address")
	}
	return s.SMTPMailSender.Send(ctx, message)
}

func (s SMTPMailSender) Send(ctx context.Context, message ReviewMail) error {
	if !singleSMTPAddress(message.To) {
		return fmt.Errorf("SMTP recipient must be a single email address")
	}
	if !singleSMTPAddress(s.From) {
		return fmt.Errorf("SMTP_FROM must be a single email address")
	}

	// Bound the SMTP exchange because it holds the user's notification lock.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.Host, s.Port))
	if err != nil {
		return fmt.Errorf("connect to SMTP: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return fmt.Errorf("open SMTP session: %w", err)
	}
	if supported, _ := client.Extension("STARTTLS"); supported {
		if err := client.StartTLS(&tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("start SMTP TLS: %w", err)
		}
	}
	if s.Username != "" && s.Password != "" {
		if err := client.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return fmt.Errorf("authenticate to SMTP: %w", err)
		}
	}
	if err := client.Mail(s.From); err != nil {
		return fmt.Errorf("set SMTP sender: %w", err)
	}
	if err := client.Rcpt(message.To); err != nil {
		return fmt.Errorf("set SMTP recipient: %w", err)
	}

	data, err := client.Data()
	if err != nil {
		return fmt.Errorf("start SMTP DATA: %w", err)
	}
	if err := writeReviewMail(data, s.From, message); err != nil {
		return fmt.Errorf("write SMTP DATA: %w", err)
	}
	if err := data.Close(); err != nil {
		return fmt.Errorf("finish SMTP DATA: %w", err)
	}
	// DATA has been accepted. A QUIT error must not cause a retry.
	_ = client.Quit()
	return nil
}

func singleSMTPAddress(value string) bool {
	if strings.ContainsAny(value, "\r\n") {
		return false
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value
}

func writeReviewMail(w io.Writer, from string, message ReviewMail) error {
	_, err := fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n",
		from, message.To, time.Now().Format(time.RFC1123Z), mime.QEncoding.Encode("UTF-8", message.Subject))
	if err != nil {
		return err
	}
	body := quotedprintable.NewWriter(w)
	if _, err := io.WriteString(body, message.Body); err != nil {
		return err
	}
	return body.Close()
}
