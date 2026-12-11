package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/notify"
)

func TestReportEventSnapshotCarriesReport(t *testing.T) {
	at := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)
	markdown := "# Penetration Test Report\n\n### 1. [CRITICAL] SQL injection\n"
	snap := reportEventSnapshot(42, "Juice Shop\nassessment", 3, markdown, at)

	if snap.Kind != notify.EventTaskReport {
		t.Errorf("kind = %q", snap.Kind)
	}
	if snap.TaskID != 42 {
		t.Errorf("task id = %d", snap.TaskID)
	}
	if snap.ReportMarkdown != markdown {
		t.Errorf("markdown was not stored verbatim:\n%s", snap.ReportMarkdown)
	}
	if snap.ReportFilename != "artex-report-task-42.md" {
		t.Errorf("filename = %q", snap.ReportFilename)
	}
	if strings.ContainsAny(snap.ReportTitle, "\r\n") {
		t.Errorf("title still contains line breaks: %q", snap.ReportTitle)
	}
	if !strings.Contains(snap.ReportBody, "Confirmed findings: 3") {
		t.Errorf("summary body missing finding count: %q", snap.ReportBody)
	}
	if !strings.Contains(snap.ReportBody, "artex-report-task-42.md") {
		t.Errorf("summary body does not mention the attachment: %q", snap.ReportBody)
	}
}

// The delivery engine must turn the stored event into one email whose
// attachment is exactly the report, not a finding card or a truncated preview.
func TestRenderReportBuildsAttachmentMessage(t *testing.T) {
	markdown := "# Penetration Test Report\n\n### 1. [HIGH] XSS\n"
	snap := reportEventSnapshot(9, "Lab target", 1, markdown, time.Now())
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	n := &Notifier{}
	msg, err := n.renderReport(&db.NotificationDelivery{
		EventKind: notify.EventTaskReport,
		Snapshot:  json.RawMessage(raw),
	}, "https://artex.example.com", notify.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Items) != 1 {
		t.Fatalf("delivered item count = %d, want 1", len(msg.Items))
	}
	if !strings.Contains(msg.Subject, "Lab target") {
		t.Errorf("subject = %q", msg.Subject)
	}
	if len(msg.Attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(msg.Attachments))
	}
	a := msg.Attachments[0]
	if a.Filename != "artex-report-task-9.md" {
		t.Errorf("filename = %q", a.Filename)
	}
	if string(a.Data) != markdown {
		t.Errorf("attached report differs from the stored markdown")
	}
	if !strings.Contains(msg.BodyText, "Confirmed findings: 1") {
		t.Errorf("summary body = %q", msg.BodyText)
	}
	if msg.HomeURL != "https://artex.example.com" {
		t.Errorf("home URL = %q", msg.HomeURL)
	}
}

func TestReportEventSnapshotKeepsLargeReport(t *testing.T) {
	markdown := strings.Repeat("finding line\n", 10000)
	snap := reportEventSnapshot(1, "Task", 0, markdown, time.Now())
	if snap.ReportMarkdown != markdown {
		t.Error("report was truncated while building the event snapshot")
	}
}
