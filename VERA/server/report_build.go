package server

import (
	"fmt"
	"strconv"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/report"
)

// reportMarkdown is the single renderer for both "download report" and
// "email report on completion". Keeping the data assembly in one place means a
// report attached to an email is byte-for-byte the report the UI would have
// downloaded at the same moment.
//
// findingCount is returned as a convenience for the completion email's short
// summary; it is the number of finding nodes that went into the report.
func (m *Manager) reportMarkdown(t *Task) (string, int, error) {
	findings, _ := t.Store.ListByKind(db.KindFinding, 1000)

	counts := map[string]int{}
	if assets := m.Assets(); assets != nil {
		// An asset-count failure degrades the summary, not the report. The
		// download endpoint has always produced the best-effort report here.
		for _, ty := range []string{"root_domain", "ip", "subdomain", "app", "service", "endpoint"} {
			ns, _ := assets.QueryByType(ty, 100000, 0)
			if len(ns) > 0 {
				counts[ty] = len(ns)
			}
		}
	}

	taskID, _ := strconv.ParseInt(t.ID, 10, 64)
	var ledger *db.CoverageLedger
	if t.CoverageEnabled && m.Assets() != nil {
		ledger, _ = m.Assets().CoverageLedger(taskID)
	}

	// A lookup failure is not an absence: collapsing a database error into an
	// empty map would render every finding as "not assessed" and make a failed
	// read look like a claim about the finding. The email path uses the same
	// fail-loud rule as the download endpoint.
	quality := map[int64]db.FindingQuality{} // pg-less deployments have no standalone rows
	if m.pg != nil {
		var err error
		quality, err = m.pg.FindingQualityByNodeID(taskID)
		if err != nil {
			return "", 0, fmt.Errorf("finding quality lookup: %w", err)
		}
	}

	md := report.Markdown(report.Input{
		Title:       t.Description,
		Goal:        t.Goal,
		GeneratedAt: time.Now(),
		AssetCounts: counts,
		Findings:    findings,
		Coverage:    ledger,
		Quality:     quality,
	})
	return md, len(findings), nil
}
