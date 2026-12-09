package learningrecord

import (
	"bytes"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
)

func TestSMTPMailSenderRejectsUnsafeRecipient(t *testing.T) {
	sender := SMTPMailSender{From: "sender@example.test"}
	for _, to := range []string{
		"review@example.test, other@example.test",
		"review@example.test\r\nBcc: other@example.test",
	} {
		err := sender.Send(t.Context(), ReviewMail{To: to})
		if err == nil || !strings.Contains(err.Error(), "SMTP recipient must be a single email address") {
			t.Errorf("宛先 %q の検証エラー = %v", to, err)
		}
	}
}

func TestWriteReviewMail(t *testing.T) {
	want := ReviewMail{To: "review@example.test", Subject: "復習のお知らせ", Body: notificationBody(2)}
	var buf bytes.Buffer
	if err := writeReviewMail(&buf, "sender@example.test", want); err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(&buf)
	if err != nil {
		t.Fatal(err)
	}
	recipients, err := message.Header.AddressList("To")
	if err != nil || len(recipients) != 1 || recipients[0].Address != want.To {
		t.Fatalf("To = %v, err = %v, want %q", recipients, err, want.To)
	}
	if message.Header.Get("Cc") != "" || message.Header.Get("Bcc") != "" {
		t.Fatal("CcまたはBccが含まれる")
	}
	subject, err := (&mime.WordDecoder{}).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || subject != want.Subject {
		t.Fatalf("件名 = %q, err = %v, want %q", subject, err, want.Subject)
	}
	contentType, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil || contentType != "text/plain" || params["charset"] != "UTF-8" {
		t.Fatalf("Content-Type = %q, charset = %q, err = %v", contentType, params["charset"], err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil || string(body) != want.Body {
		t.Fatalf("本文 = %q, err = %v, want %q", body, err, want.Body)
	}
}
