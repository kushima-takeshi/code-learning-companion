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

func TestSMTPReviewMailSenderRejectsUnsafeRecipient(t *testing.T) {
	const multiple = "review@example.test, other@example.test"
	const injected = "review@example.test\r\nBcc: other@example.test"
	for _, tc := range []struct{ configured, to string }{
		{notificationTo, "other@example.test"},
		{multiple, multiple},
		{injected, injected},
	} {
		sender := SMTPReviewMailSender{To: tc.configured, From: "sender@example.test"}
		err := sender.Send(t.Context(), ReviewMail{To: tc.to})
		if err == nil || !strings.Contains(err.Error(), "single configured address") {
			t.Errorf("宛先 %q の検証エラー = %v", tc.to, err)
		}
	}
}

func TestWriteReviewMail(t *testing.T) {
	want := ReviewMail{To: notificationTo, Subject: "復習のお知らせ", Body: notificationBody(2)}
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
