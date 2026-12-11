package notify

import (
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
)

func reportMessage(markdown string) Message {
	return Message{
		Items:    []Item{{Name: "Completed scan"}},
		Subject:  "Penetration Test Report — Juice Shop",
		BodyText: "Scan complete. Full report attached.",
		Attachments: []Attachment{{
			Filename:    "artex-report-task-12.md",
			ContentType: "text/markdown; charset=utf-8",
			Data:        []byte(markdown),
		}},
	}
}

// The report must survive as a real MIME attachment: mail clients should offer
// a .md file, and the decoded bytes must equal the rendered report exactly.
func TestEmailReportHasMultipartAttachment(t *testing.T) {
	markdown := "# Penetration Test Report — Juice Shop\n\n## Findings\n\n### 1. [HIGH] SQL injection\n\n**PoC / Evidence:**\n\n```\n' OR 1=1--\n```\n"
	raw, err := buildEmailMessage("artex@example.com", []string{"sec@example.com"}, reportMessage(markdown))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("message does not parse: %v\n%s", err, raw)
	}
	ct := msg.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "multipart/mixed") {
		t.Fatalf("Content-Type = %q, want multipart/mixed", ct)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatalf("Subject decode: %v", err)
	}
	if subject != "Penetration Test Report — Juice Shop" {
		t.Errorf("Subject = %q", subject)
	}

	_, params, err := mime.ParseMediaType(ct)
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	parts := map[string]string{}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
		if err != nil {
			t.Fatal(err)
		}
		parts[p.FileName()] = string(data)
	}
	if body := parts[""]; !strings.Contains(body, "Scan complete. Full report attached.") {
		t.Errorf("plain-text body missing: %q", body)
	}
	if got := parts["artex-report-task-12.md"]; got != markdown {
		t.Errorf("attachment differs from report:\ngot:\n%s\nwant:\n%s", got, markdown)
	}
}

func TestEmailRejectsOversizedAttachment(t *testing.T) {
	m := reportMessage(strings.Repeat("x", maxEmailAttachmentBytes+1))
	if _, err := buildEmailMessage("artex@example.com", []string{"sec@example.com"}, m); err == nil {
		t.Fatal("oversized report attachment was accepted")
	}
}

func TestEmailSanitizesAttachmentFilename(t *testing.T) {
	if got := safeAttachmentFilename("evil\r\nBcc: victim@example.com.md"); strings.ContainsAny(got, "\r\n") {
		t.Errorf("filename still contains line breaks: %q", got)
	}
	if got := safeAttachmentFilename("..\\..\\etc\\passwd"); strings.Contains(got, "\\") {
		t.Errorf("path separator survived: %q", got)
	}
	if got := safeAttachmentFilename("   "); got != "report" {
		t.Errorf("empty filename fallback = %q", got)
	}
}
