# VERA — Developer Technical Guide
## Understanding the Codebase: How Everything Fits Together

> **Project**: VERA (Vulnerability Evidence & Report Automation)  
> **Base Platform**: ARTEX — Autonomous Penetration Testing Platform  
> **Workspace**: `~/Desktop/VERA Project/VERA`  
> **Documentation**: `~/Desktop/VERA Project/Documentation/VERA-Project-Documentation.md`

---

## 1. High-Level Mental Model

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                         VERA / ARTEX SYSTEM                                  │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                              │
│  ┌──────────────┐     ┌──────────────┐     ┌──────────────┐                │
│  │   OPERATOR   │────▶│   NEXT.JS    │────▶│   GO SERVER  │                │
│  │  (Browser)   │     │   UI (8787)  │     │  (API + SSE) │                │
│  └──────────────┘     └──────────────┘     └──────┬───────┘                │
│                                                    │                        │
│                    ┌──────────────────────────────┼──────────────────┐     │
│                    ▼                              ▼                  ▼     │
│           ┌─────────────────┐            ┌──────────────┐    ┌──────────┐ │
│           │  PLANNER AGENT  │            │  WORKER AGENTS│    │ NOTIFIER │ │
│           │  (decomposes    │            │  (execute     │    │ (3s tick)│ │
│           │   goals into    │            │   intents,   │    │          │ │
│           │   intents)      │            │   run tools) │    │          │ │
│           └────────┬────────┘            └──────┬───────┘    └────┬─────┘ │
│                    │                            │               │       │
│                    └────────────────────────────┼───────────────┘       │
│                                                 ▼                       │
│                                    ┌─────────────────────────┐         │
│                                    │    POSTGRESQL           │         │
│                                    │  • Asset Graph          │         │
│                                    │  • Exploration Graph    │         │
│                                    │  • Notifications        │         │
│                                    │  • Findings & Evidence  │         │
│                                    └─────────────────────────┘         │
│                                                 │                       │
│                                    ┌────────────┴────────────┐          │
│                                    ▼                         ▼          │
│                         ┌─────────────────┐       ┌─────────────────┐   │
│                         │ RECORDING MITM  │       │  SMTP / IM      │   │
│                         │ PROXY (port 8788)│       │  CHANNELS       │   │
│                         └─────────────────┘       └─────────────────┘   │
│                                                                              │
└─────────────────────────────────────────────────────────────────────────────┘
```

**Key Insight**: VERA is NOT a separate application — it's a **feature layer** on top of ARTEX. The "scan → report → email" pipeline is implemented by:
1. Hooking into task completion
2. Reusing the existing report renderer
3. Creating a new notification event type (`task_report`)
4. Extending the email channel to carry attachments

---

## 2. Repository Structure (What Matters)

```
VERA/
├── cmd/artex/              # Entry point: flags, config, signal handling
├── server/                 # HTTP API (278 routes), Manager, Engine, Notifier
│   ├── manager.go          # Task lifecycle, LLM orchestration, completion hooks
│   ├── notifier.go         # Delivery engine (3s tick, fan-out, claim, send)
│   ├── report_build.go     # ★ SHARED REPORT RENDERER (NEW)
│   ├── report_email.go     # ★ COMPLETION HOOK (NEW)
│   ├── server.go           # Route registration, GET /api/report, settings API
│   └── ...50+ other files
├── notify/                 # Leaf package: channel adapters, no DB deps
│   ├── event.go            # ★ Snapshot + Message + Attachment types (EXTENDED)
│   ├── channel.go          # ★ ReportSender interface + CanDeliverReport (NEW)
│   ├── filter.go           # ★ Report-only filter branch (NEW)
│   ├── email.go            # ★ MIME multipart/mixed + SendReport (EXTENDED)
│   └── ...7 channel implementations
├── db/                     # All persistence (PostgreSQL)
│   ├── notification.go     # ★ Fan-out, NotificationReportEventExists (EXTENDED)
│   ├── notification_delivery.go  # ★ ClaimReportDeliveries (NEW)
│   ├── schema.sql          # 59 tables, idempotent + migrations
│   └── ...60+ other files
├── agent/                  # LLM roles: planner, worker, goals, tools
├── traffic/                # Recording MITM proxy, replay, rewrite
├── web/                    # Next.js 16 frontend (embedded via go:embed)
│   └── src/app/(main)/system/notify/page.tsx  # ★ UI toggle (NEW)
├── docs/                   # ARCHITECTURE.md, OPS.md, report-email.md
├── go.mod                  # Module: github.com/Autumn-27/artex, Go 1.26.11
└── docker-compose.yml      # artex + postgres services
```

---

## 3. The Dual-Graph Architecture (Core Concept)

### Asset Graph (Global, Shared)
```
companies → company_scope → assets (root_domain → subdomain → service → endpoint)
                                    ↓
                              task_scope (per-task view)
```
**Tables**: `companies`, `company_scope`, `assets`, `task_scope`, `task_assets`
**Code**: `db/assets.go`, `db/companies.go`, `db/company_scope.go`, `db/task_assets.go`

### Exploration Graph (Per-Task)
```
goal → spawns → intent → yields → fact → derived_from → intent → proves → finding
                          ↘ anchor ↙                    ↘ anchor ↙
```
**Node kinds**: `goal`, `intent`, `fact`, `finding`, `hint`
**Edge kinds**: `spawns`, `derived_from`, `yields`, `proves`
**Tables**: `explorations`, `exploration_nodes`, `exploration_edges`, `activity`, `coverage_ledger`
**Code**: `db/exploration.go`, `db/coverage_ledger.go`

### Anchors (The Link)
`exploration_anchors(node_id, asset_id)` — ties intents/facts/findings to assets
→ Powers **asset test coverage** and **coverage graph**

---

## 4. Engine Loop (How Scanning Works)

```
graph change (any write)
       │
       ▼
debounce (prevents thundering herd)
       │
       ▼
planner wakes (reads graph overview, coverage, scope)
       │
       ▼
dispatches 0..N intents to frontier queue
       │     (most wake-ups dispatch 0 = "no new direction")
       ▼
worker claims ONE intent (claimNext)
       │
       ▼
executes real tool via recording proxy
       │     Bash / HTTP / nuclei / nmap / sqlmap / etc.
       ▼
writes back: fact / asset / finding + per-step activity
       │
       ▼
graphs change → planner wakes again (CLOSED LOOP)
       │
       ▼
prove_goal on last goal → task status = "done"
       │
       ▼
★ VERA HOOK: queueReportEmailOnCompletion(taskID, "done")
```

**Key Files**:
- `server/engine.go` — planner loop, intent dispatch
- `server/engine_timeout.go` — timeout settlement path
- `server/manager.go` — `SetTaskStatusGuarded`, `SetTaskStatus` (completion hooks at lines 1656, 1690)

---

## 5. VERA's Addition: The Report-Email Pipeline

### 5.1 Shared Report Renderer (`server/report_build.go`)

**Purpose**: Single source of truth for both `GET /api/report` and email attachment.

```go
func (m *Manager) reportMarkdown(t *Task) (string, int, error) {
    findings, _ := t.Store.ListByKind(db.KindFinding, 1000)
    counts := assetCountsByType(m.Assets())  // best-effort
    ledger := coverageLedgerIfEnabled(t, m.Assets())
    quality := findingQualityByNodeID(taskID)  // FAIL-LOUD on error
    
    return report.Markdown(report.Input{
        Title: t.Description,
        Goal: t.Goal,
        GeneratedAt: time.Now(),
        AssetCounts: counts,
        Findings: findings,
        Coverage: ledger,
        Quality: quality,
    }), len(findings), nil
}
```

**Critical Design**: `FindingQuality` lookup **fails loud** (returns error) — collapsing a DB error into "not assessed" would turn a fault into a claim about a finding.

### 5.2 Completion Hook (`server/report_email.go`)

Called from **both** status setters to cover every completion path:

```go
func (m *Manager) queueReportEmailOnCompletion(taskID int64, status string) {
    // Guards
    if status != "done" || m.pg == nil { return }
    if !m.pg.GetBool(settingNotifyEnabled, true) { return }
    if !m.pg.GetBool(settingReportEmailEnabled, true) { return }
    
    // Idempotence: DB-side guard (survives restarts)
    exists, _ := m.pg.NotificationReportEventExists(ctx, taskID)
    if exists { return }
    
    // Render report (same as API)
    md, findingCount, _ := m.reportMarkdown(t)
    
    // Build snapshot
    snap := reportEventSnapshot(taskID, title, findingCount, md, time.Now())
    
    // Queue event
    m.pg.AddNotificationEvent(ctx, notify.EventTaskReport, 0, snap)
}
```

**Completion Paths Covered**:
1. Planner judges all goals met (`server/engine.go`)
2. Goalless task whose frontier drained
3. Timeout settlement (`server/engine_timeout.go`)

### 5.3 Event Model (`notify/event.go`)

```go
// NEW: Report-only fields on Snapshot
type Snapshot struct {
    Kind string `json:"kind"`           // "task_report"
    FindingID int64 `json:"finding_id"` // 0 for reports
    TaskID int64 `json:"task_id"`
    ReportTitle    string `json:"report_title,omitempty"`
    ReportBody     string `json:"report_body,omitempty"`
    ReportMarkdown string `json:"report_markdown,omitempty"`
    ReportFilename string `json:"report_filename,omitempty"`
    // ... existing finding fields
}

// NEW: Attachment support on Message
type Message struct {
    Items []Item
    Subject string          // "Penetration Test Report — <task>"
    BodyText string         // Short plain-text summary
    Attachments []Attachment // [{Filename, ContentType, Data}]
    HomeURL string
}
```

**Key Principle**: Report is **frozen at completion time** — later finding edits cannot rewrite what was emailed.

### 5.4 Filter Logic (`notify/filter.go`)

```go
func Match(f Filter, s Snapshot) bool {
    // Reports bypass severity/vulnclass filters entirely
    if s.Kind == EventTaskReport {
        return len(f.TaskIDs) == 0 || slices.Contains(f.TaskIDs, s.TaskID)
    }
    // ... finding filters apply normally
}
```

**Why**: A report is not a vulnerability — severity/class filters must not silently swallow it. Task filter still applies so channel scoped to Task A never receives Task B's report.

### 5.5 Delivery Engine Integration (`server/notifier.go`)

```go
func (n *Notifier) stepReports(ctx, ch, allow, baseURL) int {
    // 1. Claim report deliveries (ignores channel mode)
    deliveries, _ := n.pg.ClaimReportDeliveries(ctx, ch.ID, allow, notifyLease)
    
    // 2. Only channels implementing ReportSender get report deliveries
    rs, ok := channel.(notify.ReportSender)
    if !ok {
        // Mark failed: "channel cannot deliver report emails"
        return len(deliveries)
    }
    
    // 3. Render each as one email with attachment
    for _, dl := range deliveries {
        msg, _ := n.renderReport(dl, baseURL, limits)
        n.send(ctx, rs, cfg, msg, []*db.NotificationDelivery{dl})
    }
    return len(deliveries)
}

func (n *Notifier) renderReport(dl, baseURL, limits) (notify.Message, error) {
    snap := parseSnapshot(dl)
    return notify.Message{
        Items: []notify.Item{{Name: title, Summary: snap.Summary}},
        Subject: fmt.Sprintf("Penetration Test Report — %s", title),
        BodyText: snap.ReportBody,
        Attachments: []notify.Attachment{{
            Filename: snap.ReportFilename,
            ContentType: "text/markdown; charset=utf-8",
            Data: []byte(snap.ReportMarkdown),
        }},
        HomeURL: baseURL,
    }, nil
}
```

**Token Accounting**: Reports consume channel tokens first (1 per report), remainder goes to finding deliveries. In digest mode, a report uses the tick's single token; digest waits for next tick.

### 5.6 MIME Construction (`notify/email.go`)

```go
func buildEmailMessage(from string, to []string, m Message) (string, error) {
    if len(m.Attachments) == 0 && m.BodyText == "" {
        // Original path: single-part text/html base64
        return buildSinglePartHTML(m), nil
    }
    
    // Report path: multipart/mixed
    boundary := "artex-report-" + rand.Text()
    // Part 1: text/plain (BodyText) — short summary
    // Part 2: text/markdown (attachment) — full report
    // All parts base64 at 76 chars/line (SMTP limit, no dot-stuffing)
    
    // Guards:
    // - Filename sanitized (header injection prevention)
    // - Subject line breaks rejected
    // - Attachments > 25 MiB → permanent failure
}
```

### 5.7 Database Layer (`db/notification.go`, `db/notification_delivery.go`)

**Fan-out Guard** (prevents chat webhooks from getting report deliveries):
```go
if events[i].Kind == notify.EventTaskReport && !notify.CanDeliverReport(ch.Kind) {
    continue  // Skip this channel for report events
}
```

**Idempotence Guard** (one report per completed task, survives restarts):
```go
func (d *DB) NotificationReportEventExists(ctx, taskID) (bool, error) {
    return d.QueryRowContext(ctx, `
        SELECT EXISTS (
            SELECT 1 FROM notification_events
            WHERE kind = $1 AND snapshot->>'task_id' = $2
        )`, notify.EventTaskReport, strconv.FormatInt(taskID, 10)).Scan(&exists)
}
```

**Claiming** (reports claimed regardless of channel mode):
```go
func (d *DB) ClaimReportDeliveries(ctx, channelID, limit, lease) {
    // No mode filter — reports are always realtime self-contained emails
    // Excludes task_report from ordinary claims to prevent double-claim
}
```

---

## 6. Configuration & Settings

### Database Settings (in `settings` table)
| Key | Default | Description |
|-----|---------|-------------|
| `notify_enabled` | `true` | Master kill switch |
| `notify_report_email_enabled` | `true` | Report email toggle |
| `notify_public_base_url` | `""` | Backlink base for finding notifications |
| `notify_digest_interval_min` | `30` | Digest period |
| `notify_summary_max_runes` | `120` | Summary truncation |
| `notify_assets_max_shown` | `3` | Asset list truncation |

### Email Channel Config (`notification_channels.config` JSONB)
```json
{
  "host": "smtp.example.com",
  "port": 587,
  "from": "artex@example.com",
  "to": ["security@example.com"],
  "username": "artex",
  "password": "***",
  "tls": false        // true = implicit TLS (port 465), false = STARTTLS
}
```
**Security**: Changing `host`, `port`, or `tls` requires re-entering password (destination keys).

### API Endpoints
| Method | Path | Purpose |
|--------|------|---------|
| `GET` | `/api/report?task=<id>` | Markdown report (same renderer as email) |
| `GET` | `/api/settings` | Includes `notify_report_email_enabled` |
| `PUT` | `/api/settings` | Accepts `notify_report_email_enabled` |
| `GET` | `/api/notify/channels` | List channels |
| `POST` | `/api/notify/channels` | Create channel (kind=email) |
| `GET` | `/api/notify/deliveries` | Delivery history |
| `POST` | `/api/notify/deliveries/{id}/retry` | Manual retry |

---

## 7. Running the Tests (Verify Your Understanding)

```bash
cd ~/Desktop/VERA\ Project/VERA

# Build everything
go build ./...

# Run the packages VERA touches
go test ./notify ./server ./db ./report

# Vet (should be clean)
go vet ./notify ./db ./server ./report
```

**Expected Output**:
```
ok   github.com/Autumn-27/artex/notify   3.474s
ok   github.com/Autumn-27/artex/server  22.140s
ok   github.com/Autumn-27/artex/db       0.071s
ok   github.com/Autumn-27/artex/report   (cached)
```

**Key Test Files to Read**:
- `notify/report_test.go` — Report event filtering, attachment-capable channels
- `notify/email_attachment_test.go` — MIME structure, 25 MiB guard, filename sanitizer
- `server/report_email_test.go` — Snapshot carries report verbatim, renderReport builds attachment message, large reports not truncated

---

## 8. Common Developer Tasks

### Add a New Channel That Can Deliver Reports
1. Implement `notify.ReportSender` interface on your channel struct
2. Add `SendReport(ctx, cfg, msg) (int, error)` — can delegate to `Send`
3. Register in `notify/channel.go` registry
4. `notify.CanDeliverReport` will automatically return `true`

### Modify Report Content
Edit `server/report_build.go` — changes apply to **both** API download and email.

### Change Email Template/Subject
Edit `server/notifier.go` → `renderReport()` — builds the `notify.Message`.

### Add a New Completion Path
Call `m.queueReportEmailOnCompletion(taskID, status)` after terminal status is persisted (see `manager.go` lines 1656, 1690).

### Debug Delivery Issues
```bash
# Check delivery history
curl -H "Authorization: Bearer $TOKEN" http://localhost:8787/api/notify/deliveries

# Look for event_kind=task_report, state=sent/failed/retry
```

---

## 9. Security Considerations (Built-In)

| Concern | Mitigation |
|---------|------------|
| Header injection via filename | `safeAttachmentFilename()` strips `\r\n\/"`; `;` |
| Subject line injection | `hasLineBreak()` check on subject |
| Credentials over plaintext | `smtp.PlainAuth` refuses unencrypted; explicit error message |
| SSRF via SMTP host | `blockInternalDial` dial guard (same as HTTP channels) |
| Oversized attachments | 25 MiB hard limit → permanent failure |
| Report tampering post-delivery | Report frozen in event snapshot at completion |
| Cross-task report leakage | Task filter enforced in `notify.Match` |
| Chat webhook spam | `CanDeliverReport` prevents non-attachment channels from receiving reports |

---

## 10. Limitations (Documented Future Work)

| Limitation | Why | Effort |
|------------|-----|--------|
| Markdown only (no PDF/HTML) | `notify.Attachment` supports arbitrary bytes; renderer swap needed | Medium |
| Global recipients only | Channel config is global; per-task recipients need new schema | Medium |
| Done tasks only | No partial reports on timeout/failed | Low |
| No scheduling | Scheduler exists but not wired to "scan nightly + mail" | Medium |
| Frontend not compiled in dev | `npm ci && npm run build:static` required before deploy | Trivial |
| No live E2E test | Needs real SMTP + PostgreSQL + LLM in CI | Medium |

---

## 11. Quick Reference: Key Code Locations

| Task | File:Function/Struct |
|------|----------------------|
| Report rendering | `server/report_build.go:reportMarkdown` |
| Completion hook | `server/report_email.go:queueReportEmailOnCompletion` |
| Event snapshot builder | `server/report_email.go:reportEventSnapshot` |
| Delivery engine tick | `server/notifier.go:step` |
| Report delivery step | `server/notifier.go:stepReports` |
| Report → Message | `server/notifier.go:renderReport` |
| MIME email build | `notify/email.go:buildEmailMessage` |
| SendReport impl | `notify/email.go:SendReport` |
| Filter matching | `notify/filter.go:Match` |
| ReportSender interface | `notify/channel.go:ReportSender` |
| CanDeliverReport | `notify/channel.go:CanDeliverReport` |
| Fan-out guard | `db/notification.go:FanOutPendingEvents` (line 376) |
| Idempotence check | `db/notification.go:NotificationReportEventExists` |
| Claim report deliveries | `db/notification_delivery.go:ClaimReportDeliveries` |
| UI toggle | `web/src/app/(main)/system/notify/page.tsx` |
| Settings API | `server/server.go:getSettings` / `putSettings` |

---

## 12. Mental Checklist: "Do I Understand the Flow?"

- [ ] Task completes → which two functions in `manager.go` call the hook?
- [ ] How does the system guarantee **exactly one** report email per task?
- [ ] Why does `FindingQuality` lookup fail loud instead of returning empty map?
- [ ] How does a report event bypass severity/vulnclass filters but respect task filter?
- [ ] Why does `ClaimReportDeliveries` ignore channel mode?
- [ ] What prevents a DingTalk channel from receiving a 5 MB Markdown attachment?
- [ ] Where is the report Markdown stored — in the event or re-rendered at send time?
- [ ] How does the 3-second notifier tick interact with channel rate limits?
- [ ] What happens if SMTP returns 450 (greylisting) vs 550 (user unknown)?
- [ ] Where would you add PDF rendering without changing the delivery pipeline?

---

## 13. Next Steps for a New Developer

1. **Run it locally**: `docker compose up -d --build` in `VERA/`, claim setup token, configure LLM + email channel
2. **Read the tests**: Start with `notify/report_test.go` and `server/report_email_test.go`
3. **Trace a completion**: Add log statements in `queueReportEmailOnCompletion` → `stepReports` → `renderReport` → `SendReport`
4. **Modify the report**: Edit `report_build.go`, verify both API and email change
5. **Read the docs**: `docs/report-email.md` (feature guide), `docs/ARCHITECTURE.md` (code-level map), `docs/OPS.md` (operations)

---

*Generated for the VERA Project — Fourth Year Project (Vulnerability Scan → Report → Email)*  
*Based on ARTEX `github.com/Autumn-27/artex`, release line v0.7.0 `[Unreleased]`*  
*Last updated: 2 December 2026*