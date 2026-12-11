package server

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/notify"
)

// settingReportEmailEnabled is the global switch for "email the final report
// when a task completes". It defaults to on: an operator who has configured an
// email channel expects the pipeline to work without a hidden second toggle.
// The master notify_enabled switch still applies.
const settingReportEmailEnabled = "notify_report_email_enabled"

// queueReportEmailOnCompletion records a task_report delivery event after a
// successful completion. Delivery itself is handled by the existing Notifier,
// so retries, rate limits, the token bucket and the delivery history all work
// exactly as they do for finding notifications.
//
// Best-effort by design: reporting is a convenience product, and a broken
// notification path must never turn a finished task into a failed one.
func (m *Manager) queueReportEmailOnCompletion(taskID int64, status string) {
	if status != "done" || m.pg == nil {
		return
	}
	if !m.pg.GetBool(settingNotifyEnabled, true) || !m.pg.GetBool(settingReportEmailEnabled, true) {
		return
	}

	ctx := context.Background()
	exists, err := m.pg.NotificationReportEventExists(ctx, taskID)
	if err != nil {
		log.Printf("[report-email] task=%d report-event lookup: %v", taskID, err)
		return
	}
	if exists {
		return // one report per completed task, even across restarts/re-settles
	}

	t, ok := m.Task(strconv.FormatInt(taskID, 10))
	if !ok {
		log.Printf("[report-email] task=%d completed but its handle is gone; no report emailed", taskID)
		return
	}
	md, findingCount, err := m.reportMarkdown(t)
	if err != nil {
		log.Printf("[report-email] task=%d report generation: %v", taskID, err)
		return
	}
	if strings.TrimSpace(md) == "" {
		log.Printf("[report-email] task=%d produced an empty report; skipping", taskID)
		return
	}

	title := t.Description
	if strings.TrimSpace(title) == "" {
		title = t.Name
	}
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("Task #%d", taskID)
	}
	snap := reportEventSnapshot(taskID, title, findingCount, md, time.Now())
	if _, err := m.pg.AddNotificationEvent(ctx, notify.EventTaskReport, 0, snap); err != nil {
		log.Printf("[report-email] task=%d failed to queue report event (task result unaffected): %v", taskID, err)
		return
	}
	log.Printf("[report-email] task=%d queued final report (%d findings)", taskID, findingCount)
}

// reportEventSnapshot builds the payload stored on notification_events. It is
// deliberately pure so the shape is unit-testable without PostgreSQL.
//
// The rendered Markdown is stored at completion time: a later edit to a
// finding must not rewrite what was emailed as the final report.
func reportEventSnapshot(taskID int64, title string, findingCount int, markdown string, at time.Time) notify.Snapshot {
	// The title becomes an email Subject header; line breaks would inject headers.
	title = strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(title))
	return notify.Snapshot{
		Kind:        notify.EventTaskReport,
		TaskID:      taskID,
		Name:        title,
		Summary:     fmt.Sprintf("Completed with %d confirmed findings", findingCount),
		ReportTitle: title,
		ReportBody: fmt.Sprintf("The ARTEX scan task %q has completed.\n\nConfirmed findings: %d\nGenerated: %s\n\nThe full report is attached as %s.",
			title, findingCount, at.Format("2006-01-02 15:04:05"), fmt.Sprintf("artex-report-task-%d.md", taskID)),
		ReportMarkdown: markdown,
		ReportFilename: fmt.Sprintf("artex-report-task-%d.md", taskID),
	}
}
