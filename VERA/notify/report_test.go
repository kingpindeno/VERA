package notify

import "testing"

// A completion report is not a vulnerability. Severity and vulnclass filters
// must not silently swallow it, but the task filter still decides who receives
// which task's report.
func TestReportEventIgnoresSeverityAndVulnclassFilters(t *testing.T) {
	report := Snapshot{Kind: EventTaskReport, TaskID: 7, Summary: "scan finished"}

	filters := []Filter{
		{MinSeverity: "critical"},
		{VulnClassInclude: []string{"sqli"}},
		{VulnClassExclude: []string{"xss"}},
		{OnStatusChange: true},
	}
	for i, f := range filters {
		if !Match(f, report) {
			t.Errorf("filter %d dropped a completion report: %+v", i, f)
		}
	}

	// A finding event still obeys the same filters, so this is a report-only
	// exception rather than a general weakening of filtering.
	finding := Snapshot{Kind: EventFindingCreated, TaskID: 7, Severity: "low", VulnClass: "sqli"}
	if Match(Filter{MinSeverity: "high"}, finding) {
		t.Error("low-severity finding passed a high-severity filter")
	}
}

func TestOnlyAttachmentCapableChannelsCanDeliverReports(t *testing.T) {
	if !CanDeliverReport(KindEmail) {
		t.Error("SMTP should be able to deliver report attachments")
	}
	for _, kind := range []string{KindDingTalk, KindFeishu, KindTelegram, KindWebhook, "unknown"} {
		if CanDeliverReport(kind) {
			t.Errorf("channel %q should not receive report deliveries", kind)
		}
	}
}

func TestReportEventRespectsTaskFilter(t *testing.T) {
	report := Snapshot{Kind: EventTaskReport, TaskID: 7}
	if Match(Filter{TaskIDs: []int64{8, 9}}, report) {
		t.Error("report reached a channel scoped to other tasks")
	}
	if !Match(Filter{TaskIDs: []int64{7, 8}}, report) {
		t.Error("report was dropped by a channel scoped to its own task")
	}
	if !Match(Filter{}, report) {
		t.Error("unrestricted channel did not receive the report")
	}
}
