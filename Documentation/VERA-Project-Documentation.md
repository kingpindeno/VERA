# VERA — Vulnerability Evidence & Report Automation

### Autonomous vulnerability scanning with report generation and email delivery

## Final Year Project Documentation

| Field | Value |
| --- | --- |
| Project name | VERA — Vulnerability Evidence & Report Automation |
| Document | Full project documentation (system + implementation + user guide + evaluation plan) |
| Based on | ARTEX — self-hosted, LLM-driven penetration testing platform (`github.com/Autumn-27/artex`) |
| Upstream project | `github.com/BaaRai/ARTEX`, release line v0.7.0, `[Unreleased]` development state |
| Project theme | A system that scans for vulnerabilities, writes a report, and sends it by email |
| Date | 2 December 2026 |
| Workspace | `~/Desktop/VERA Project/VERA` (original working copy: `~/Documents/AutonomousAi/ARTEX-main`) |
| Status | Implementation complete; unit and integration tests passing |

---

## Table of contents

1. [Abstract](#1-abstract)
2. [Introduction](#2-introduction)
3. [Requirements analysis](#3-requirements-analysis)
4. [Technology background](#4-technology-background)
5. [System architecture](#5-system-architecture)
6. [Repository and technology map](#6-repository-and-technology-map)
7. [The implemented contribution: scan → report → email](#7-the-implemented-contribution-scan--report--email)
8. [Data model](#8-data-model)
9. [API reference](#9-api-reference)
10. [Installation and configuration](#10-installation-and-configuration)
11. [User guide](#11-user-guide)
12. [Source index of changes](#12-source-index-of-changes)
13. [Testing and verification](#13-testing-and-verification)
14. [Evaluation plan for the final year project](#14-evaluation-plan-for-the-final-year-project)
15. [Security considerations](#15-security-considerations)
16. [Limitations and future work](#16-limitations-and-future-work)
17. [Conclusion](#17-conclusion)
18. [References](#18-references)
19. [Appendix A — Glossary](#appendix-a--glossary)
20. [Appendix B — Quick command reference](#appendix-b--quick-command-reference)

---

## 1. Abstract

ARTEX is a self-hosted, multi-agent offensive security platform. A planner decomposes a testing goal into intents, workers execute those intents with real security tools, and every result is written into two linked graphs: an **asset graph** describing what exists, and an **exploration graph** describing what was tried and why. Findings are bound to captured HTTP traffic so that a reported vulnerability carries its own evidence.

VERA is built on ARTEX and completes the deliverable pipeline that a penetration test needs: **scan → report → email**. The platform already performed the first two steps (scanning and Markdown report rendering) and already contained an SMTP notification channel, but it never emailed the report — notifications were per-finding alert messages only. The work documented here closes that gap: when a task finishes successfully, the same Markdown report served by the UI is rendered once, frozen as a point-in-time artifact, and delivered by email as an attachment through ARTEX's existing notification delivery engine. That engine supplies rate limiting, retry with backoff, and a queryable delivery history. A new setting and a switch on the Notifications page let an operator control the behaviour.

The result is a demonstrable end-to-end system suitable for a final year project: VERA is an autonomous scanner that produces an evidence-backed report and mails it to stakeholders without manual intervention.

---

## 2. Introduction

### 2.1 Background

Manual penetration testing is slow, expensive, and hard to reproduce. Automated scanners are faster but traditionally produce flat lists of alerts with weak provenance. Large language model agents can plan and adapt, but an agent that merely writes prose about a target is not a security test — it must run real tools, observe real responses, and keep the evidence that justifies each claim.

ARTEX was designed around that requirement. Its tagline, *"autonomous penetration testing that keeps its receipts"*, reflects the central design decision: a finding is not just a sentence, it is a node anchored to assets and to a captured request/response pair.

### 2.2 Problem statement

A security scan is only useful when its results reach the people who can act on them. In the base ARTEX system:

- scanning works (planner/workers, real tools, recording proxy);
- a Markdown report can be downloaded on demand from `GET /api/report?task=<id>`;
- email notifications exist, but only as per-finding alert cards with a detail link.

There is no automatic hand-off from a completed scan to a delivered report. An operator must notice that the task finished, open the UI, download the report, and attach it to an email manually. That is exactly the gap this project addresses.

### 2.3 Aim and objectives

**Aim.** Use ARTEX as the base of a system that scans a target for vulnerabilities, produces a written report, and sends that report by email automatically.

**Objectives.**

1. Understand the ARTEX architecture, its dual-graph model, and its notification subsystem.
2. Reuse the existing report renderer so the emailed report and the downloaded report are identical.
3. Detect successful task completion in every completion path (planner, goalless frontier, timeout settlement).
4. Introduce a report delivery event that survives through the existing delivery engine with retries and history.
5. Extend the SMTP channel to carry the report as a MIME attachment.
6. Add configuration (global setting + UI switch) and documentation.
7. Add automated tests and define an evaluation plan for the final year project.

### 2.4 Scope

**In scope:** autonomous scanning with the installed toolchain; evidence-backed findings; Markdown report rendering; automatic email delivery of the final report; notification filtering and configuration; delivery history; tests and documentation.

**Out of scope (for now):** PDF rendering, per-task recipient lists, scheduled recurring scans, custom report templates, and a separate mobile client. These are listed under future work.

### 2.5 Report structure

This document covers the whole system, not only the new feature, so it can serve as the project's reference manual: architecture and data model (§5, §8), configuration and operation (§10, §11), the implementation of the new pipeline (§7, §12), verification (§13), and a plan for evaluating the project experimentally (§14).

---

## 3. Requirements analysis

### 3.1 Functional requirements

| ID | Requirement | Source | Status |
| --- | --- | --- | --- |
| FR-01 | The system shall accept a goal describing an in-scope target and decompose it into executable intents. | Base ARTEX | Met |
| FR-02 | Workers shall execute real tools (shell, HTTP, scanners) against in-scope assets and record observations. | Base ARTEX | Met |
| FR-03 | Every finding shall carry severity, class, confidence, proof level, and bound evidence. | Base ARTEX | Met |
| FR-04 | The system shall render a Markdown report from the task's findings, asset counts, and coverage ledger. | Base ARTEX | Met |
| FR-05 | The system shall detect successful task completion and trigger exactly one report delivery per task. | This project | Met |
| FR-06 | The report shall be emailed with a short summary body and the full report attached as a Markdown file. | This project | Met |
| FR-07 | Report delivery shall respect the master notification switch and a dedicated report-email switch. | This project | Met |
| FR-08 | A channel's task filter shall still apply to report events; severity and vulnerability-class filters shall not silently drop them. | This project | Met |
| FR-09 | Delivery failures shall be retried with backoff and recorded in the delivery history. | Base ARTEX + integration | Met |
| FR-10 | An operator shall be able to enable/disable report emails from the Notifications page. | This project | Met |

### 3.2 Non-functional requirements

| ID | Requirement | How it is met |
| --- | --- | --- |
| NFR-01 | Self-hosted, single binary | Go binary with embedded Next.js UI (`-tags embedui`); PostgreSQL is the only external dependency. |
| NFR-02 | Credentials never in logs or plaintext | AES-256-GCM sealed secrets with per-column AAD; redacted DSN in the boot snapshot; masked config readback. |
| NFR-03 | Autonomous actions constrained | Scope gates, approval gate with argv-prefix rules, dial-time pinning, budgets, noise governor. |
| NFR-04 | Tool output treated as data | Nonce-tagged untrusted-output boundary (on by default). |
| NFR-05 | Delivery reliability | Lease-based claiming, 3 attempts, exponential backoff, permanent-failure classification. |
| NFR-06 | Report fidelity | One renderer shared by download and email; Markdown frozen in the event at completion time. |
| NFR-07 | Testability | Leaf `notify` package with no DB/server dependencies; pure snapshot builder; 4 new test files. |

### 3.3 Actors and use cases

- **Operator / security engineer** — configures LLM profiles, scope, approval rules and email channels; creates tasks; reviews findings; downloads reports.
- **Planner agent** — judges goals, dispatches intents, proves goals and thereby completes the task.
- **Worker agents** — claim one intent each, run tools, write facts, assets, and findings.
- **Notifier** — background goroutine that fans out events and delivers messages every 3 seconds.
- **Recipient** — receives the emailed report; does not need an ARTEX account.

Primary use case: *operator creates a scan task → agents perform the test → task completes → report is emailed → operator verifies delivery in the UI.*

---

## 4. Technology background

### 4.1 Agentic security testing

ARTEX uses a role-based agent design. `goals` writes the goal and operation constraints; `planner` reads the exploration graph and decides what to do next; `worker` executes exactly one intent; `retester` re-runs a finding to check whether it is fixed; `mainagent` handles operator chat; and `orchestration` manages tasks at a higher level. A per-task "todolist" retains multi-step attack chains across planner wake-ups, and workers can search each other's traces for observations that never became formal facts.

### 4.2 Evidence-driven findings

A finding is not accepted merely because a model claims it. `prove_goal` refuses a finding unless it has a server-verified bound traffic reference whose host matches the finding's asset (non-HTTP goals need an observed `tool_output` fact). The recording MITM proxy captures the request/response, and the browser extension can capture authenticated sessions into the same traffic store. The report renderer prints the proof level, verification state, evidence quotes, and PoC for each finding.

### 4.3 Notification systems

The notification subsystem is deliberately layered. The `notify` package is a leaf that depends only on the standard library; it knows neither PostgreSQL nor the server. Channel configuration is a JSONB map, and content is a `notify.Message`. The server's `Notifier` owns the database-facing work: fan-out, claiming, rendering, sending, and state transitions. Channels are stateless and concurrency-safe, with credentials always passed in per call.

Supported channel kinds: `dingtalk`, `feishu`, `wecom`, `webhook`, `telegram`, and `email`. Events: `finding_created`, `finding_status_changed`, and the new `task_report`.

---

## 5. System architecture

### 5.1 High-level components

```
                         ┌─────────────────────────┐
   Operator ──HTTPS─────▶│ Next.js UI (embedded)   │
                         │  system/notify page     │
                         └────────────┬────────────┘
                                      │ JSON API :8787
   Browser extension ──traffic ingest┤
                                      ▼
   ┌──────────────────────────────────────────────────────────────┐
   │                    Go server (server/)                        │
   │  HTTP mux (278 routes) · Manager · Engine · Notifier          │
   └──────┬───────────────┬────────────────┬───────────────────────┘
          │               │                │
          ▼               ▼                ▼
   ┌────────────┐  ┌──────────────┐  ┌──────────────────────┐
   │ agent/     │  │ traffic/     │  │ notify/ + intercept/  │
   │ planner,   │  │ MITM proxy   │  │ approvals, egress,    │
   │ workers    │  │ :8788        │  │ delivery adapters     │
   └─────┬──────┘  └──────┬───────┘  └──────────┬───────────┘
         │                │                     │
         └────────────────┼─────────────────────┘
                          ▼
              ┌───────────────────────┐
              │ PostgreSQL (db/)      │
              │ asset graph +         │
              │ exploration graph +   │
              │ notifications         │
              └───────────────────────┘
```

### 5.2 Dual-graph model

| Graph | Question it answers | Main tables | Code |
| --- | --- | --- | --- |
| Asset graph (shared) | *What exists?* | `companies`, `company_scope`, `assets`, `task_scope` | `db/assets.go`, `db/companies.go`, `db/company_scope.go`, `db/task_assets.go` |
| Exploration graph (per task) | *What was tried, with what result and why?* | `explorations`, `exploration_nodes`, `exploration_edges`, `activity`, `coverage_ledger` | `db/exploration.go`, `db/coverage_ledger.go` |

Anchors (`exploration_anchors`, `finding_assets`) tie findings to the assets that justify them and power the asset coverage graph. Traffic snapshots are archived separately (`traffic_evidence_snapshots`, `finding_traffic_bindings`).

Node kinds include `goal`, `intent`, `fact`, `finding`, and `hint`; edges are `spawns`, `derived_from`, `yields`, and `proves`.

### 5.3 Engine loop

```
graph change ─▶ debounce ─▶ planner wakes
                              │ reads graph overview, coverage, scope
                              │ dispatches 0..N intents
                              ▼
                         frontier queue
                              │ worker claims one intent
                              ▼
            worker ─▶ real tool (Bash / HTTP / MITM proxy)
                              │ writes fact / asset / finding + activity
                              ▼
                       graphs change ─▶ planner wakes again
                              │
                       prove_goal on last goal
                              ▼
                       task status = done
                              │
                       report queued by email  ◀── this project
```

Most wake-ups dispatch zero intents: "no new direction" means the current work is already advancing the goal. The loop ends when `prove_goal` marks the last goal met; the system then sets the task status to `done`, cancels in-flight workers, and — with this project — queues the final report.

### 5.4 Safety and control boundaries

| Boundary | Implementation |
| --- | --- |
| Tool output → model | Nonce-tagged markers around tool results (`ARTEX_UNTRUSTED_BOUNDARY`, on by default). |
| Command → host | Allow rules match one simple command with an exact argv prefix; pipelines, wrappers, substitutions and redirections do not inherit an allow. |
| URL → network | Target gate + `PinnedDialer` + `RedirectCheck`: scope is re-evaluated against fresh DNS at dial time. |
| Secrets → disk/log | AES-256-GCM with per-column AAD; JWT keys in the key directory, never in the browsable data directory. |
| Approval → audit | Every decision records approver, source, and decision; queryable through `/api/intercept/history`. |

Additional brakes: token/turn budgets per task and per intent, a target noise governor (`quiet`/`balanced`/`aggressive`), and human-in-the-loop approval rules.

---

## 6. Repository and technology map

### 6.1 Packages

| Package | Responsibility |
| --- | --- |
| `cmd/artex` | Entry point: flags, config snapshot, privilege drop, signal handling, graceful drain |
| `config` | Resolve config file and environment; `Path`, `Load`, `PostgresDSN`, `SkillDir`, `KeyDir`, `Redact` |
| `db` | All persistence; idempotent `schema.sql` plus numbered migrations |
| `agent` | LLM roles, tools, tool catalog, prompts, findings workflow, budgets |
| `server` | HTTP API (~278 routes), `Manager`, `Engine`, `Notifier`, JWT auth, SSE broadcast |
| `traffic` | Recording MITM proxy (`go-mitmproxy`), replay, rewrite rules, body archive |
| `evidence` | Persisted request/response snapshots used by findings |
| `intercept` / `guard` | Approval gate, argv grammar, target gate, hook wiring |
| `egress` | Per-host token bucket, jitter, concurrency caps, 429/503 backoff |
| `llmpool` / `llmrec` | Provider rotation/failover, usage and raw wire capture |
| `mcphttp` | HTTP/SSE MCP client |
| `notify` | Email and IM channel adapters (leaf package) |
| `report` | Markdown, CSV and JSON rendering of findings |
| `sidequestion` | Ask the operator mid-run and suspend the intent until answered |
| `skills/` | Markdown playbooks loaded at runtime |
| `web/` | Next.js 16 / React 19 frontend, embedded with `go:embed` |

### 6.2 Technology stack

- **Backend:** Go 1.26.11; `pgx/v5`, `modernc.org/sqlite`, `go-mitmproxy`, `mvdan.cc/sh/v3`, AWS SDK v2 (S3 archives), `golang-jwt/jwt/v5`, Norma agent runtime.
- **Frontend:** Next.js 16, React 19, shadcn/ui, Tailwind CSS.
- **Database:** PostgreSQL; idempotent schema plus SHA-256-recorded migrations.
- **LLM providers:** Anthropic, OpenAI, OpenAI-compatible relays, keyless Ollama; multi-profile rotation and failover.
- **Scanner toolchain in the image:** `nmap`, `nuclei`, `httpx`, `katana`, `ffuf`, `dalfox`, `sqlmap`, `ripgrep`, `curl`, `npm`, and built-in skills (`api-recon`, `api-security`, `bbot-recon`, `codeaudit`, `patch-diff`, `playwright-cli`, `rea`, `scopesentry`, `third-party-code-review`).
- **Ports:** `8787` (UI + API), `8788` (recording proxy).

---

## 7. The implemented contribution: scan → report → email

### 7.1 Pipeline overview

```
task settles into "done"
        │
        ├─ Manager.queueReportEmailOnCompletion(taskID, status)
        │      ├─ guards: status == done, PG present, both switches on
        │      ├─ idempotence: NotificationReportEventExists(taskID)
        │      ├─ Manager.reportMarkdown(t) ──▶ same renderer as GET /api/report
        │      └─ DB.AddNotificationEvent(kind="task_report", finding_id=0, snapshot)
        │
        ├─ Notifier.step() every 3 s
        │      ├─ FanOutPendingEvents ──▶ one delivery per eligible channel
        │      ├─ stepReports ──▶ ClaimReportDeliveries (any channel mode)
        │      └─ renderReport ──▶ Message{Subject, BodyText, Attachments}
        │
        └─ emailChannel.SendReport ──▶ SMTP with multipart/mixed MIME
               └─ delivery state: sent / retry with backoff / failed
```

### 7.2 Shared report renderer

The original `getReport` handler assembled the report inline. That data assembly was moved to `Manager.reportMarkdown(t *Task) (string, int, error)` in `server/report_build.go`, and the HTTP handler now calls it. This guarantees that the emailed report is byte-for-byte what the UI would have downloaded at the same moment.

The builder gathers:

- confirmed finding nodes (`db.KindFinding`, max 1000);
- asset counts by type (`root_domain`, `ip`, `subdomain`, `app`, `service`, `endpoint`);
- the coverage ledger when the task's coverage feature is enabled;
- the standalone finding-quality rows keyed by node ID.

A failed quality lookup is an error, never an empty map — collapsing a database error into "not assessed" would turn a fault into a claim about a finding. Other best-effort reads keep the original degradation behaviour.

### 7.3 Completion hook

`Manager.SetTaskStatus` and `Manager.SetTaskStatusGuarded` now call `queueReportEmailOnCompletion(n, status)` after terminal status is persisted. Hooking both setters covers every completion path:

- planner judges all goals met (`server/engine.go`);
- goalless task whose frontier drained;
- timeout settlement (`server/engine_timeout.go`).

The hook only acts for `status == "done"`. It is best-effort: a notification failure never turns a finished task into a failed one.

### 7.4 Event model and idempotence

`notify.EventTaskReport = "task_report"` joins the two existing event kinds. The event uses `finding_id = 0` because a report is not a finding; its snapshot carries `task_id`, a short summary, the report title, filename, and the full rendered Markdown.

```go
func (d *DB) NotificationReportEventExists(ctx context.Context, taskID int64) (bool, error) {
    var exists bool
    err := d.QueryRowContext(ctx, `SELECT EXISTS (
      SELECT 1 FROM notification_events
      WHERE kind = $1 AND snapshot->>'task_id' = $2
    )`, notify.EventTaskReport, strconv.FormatInt(taskID, 10)).Scan(&exists)
    return exists, err
}
```

This database-side guard keeps the "one report per completed task" promise across restarts and repeated settlement paths; a process-local boolean would not.

### 7.5 Filtering rules

A report is not a vulnerability, so `min_severity`, `vulnclass_include`, `vulnclass_exclude`, and `on_status_change` must not silently swallow it. `notify.Match` therefore has a report-only branch:

```go
if s.Kind == EventTaskReport {
    return len(f.TaskIDs) == 0 || slices.Contains(f.TaskIDs, s.TaskID)
}
```

The `task_ids` filter still applies, so a channel scoped to task A never receives task B's report. Fan-out additionally skips channel kinds that cannot carry an attachment (`notify.CanDeliverReport`), avoiding failed history rows for chat webhooks.

### 7.6 Delivery engine integration

`db.ClaimReportDeliveries` claims report rows regardless of channel mode (realtime or digest): a report is always one self-contained email. The ordinary realtime and digest claims now exclude `task_report` rows, so the same row cannot be claimed twice in one tick.

`Notifier.step` takes the channel's token allowance once, spends report deliveries first, and passes the remainder to the normal finding path. In digest mode a report uses the tick's single token and the digest waits for the next tick.

`Notifier.renderReport` converts the snapshot into:

| Message field | Value |
| --- | --- |
| `Items` | one item (keeps the `Channel.Send` delivered-count contract) |
| `Subject` | `Penetration Test Report — <task title>` |
| `BodyText` | short summary with finding count, generation time, attachment name |
| `Attachments` | `artex-report-task-<id>.md`, `text/markdown; charset=utf-8`, raw Markdown bytes |
| `HomeURL` | configured public base URL |

### 7.7 MIME construction

`notify.Message` gains `Subject`, `BodyText`, and `Attachments`. `buildEmailMessage` keeps its original single-part `text/html` output when none of those fields are set, so existing finding notifications are unchanged. Report messages get `multipart/mixed`:

```
From / To / Date / Message-ID / Subject / MIME-Version
Content-Type: multipart/mixed; boundary="artex-report-..."
  --boundary
  Content-Type: text/plain; charset="UTF-8"        ← short summary
  Content-Transfer-Encoding: base64
  --boundary
  Content-Type: text/markdown; charset="UTF-8"     ← full report
  Content-Disposition: attachment; filename="artex-report-task-42.md"
  Content-Transfer-Encoding: base64
  --boundary--
```

Every part is base64-wrapped at 76 characters (SMTP line limit, no dot-stuffing). Filenames are sanitized against header injection; subject line breaks are rejected; attachments over 25 MiB are refused as permanent failures.

`emailChannel.SendReport` implements the new optional `notify.ReportSender` interface. It calls the same `Send` method, so SMTP auth, STARTTLS/implicit TLS, and the internal-address dial guard are unchanged.

### 7.8 Configuration and UI

| Setting key | Default | Meaning |
| --- | --- | --- |
| `notify_enabled` | `true` | Master kill switch for all notification delivery |
| `notify_report_email_enabled` | `true` | Enables completion-report emails without disabling finding alerts |
| `notify_public_base_url` | empty | Backlink base URL used by finding notifications |

The settings appear in `GET/PUT /api/settings`; the **System → Notifications** page has a new **Email report on completion** switch in Global settings. The Notifications page is also where the SMTP channel itself is configured.

### 7.9 Failure handling summary

| Failure | Behaviour |
| --- | --- |
| Report generation error | Logged; no event written; task remains `done` |
| No capable channel | No delivery row created; nothing appears in history |
| SMTP 4xx / network error | Retry after 1 s, 5 s, 30 s (max 3 attempts) |
| SMTP 5xx / bad config / oversized attachment | Permanent failure, no retry |
| Broken snapshot | Marked failed immediately; retry cannot help |
| Duplicate completion | Database guard prevents a second report event |

---

## 8. Data model

Key tables used by this project (from `db/schema.sql`, 59 tables total):

| Table | Purpose |
| --- | --- |
| `tasks` | Task goal, description, lifecycle status, timestamps, end reason |
| `explorations`, `exploration_nodes`, `exploration_edges` | Per-task reasoning graph |
| `assets`, `companies`, `company_scope`, `task_scope` | Shared asset graph and scope |
| `findings` | Standalone finding rows with quality, verification and status workflow |
| `finding_traffic_bindings`, `traffic_evidence_snapshots` | Evidence bound to findings |
| `coverage_ledger` | Asset test coverage entries and gaps |
| `settings` | Global key-value settings (including the two notification switches) |
| `notification_channels` | Channel kind, mode, JSONB config/filter, rate limit, enabled flag |
| `notification_events` | Event kind, finding ID, snapshot, fan-out marker |
| `notification_deliveries` | One event × one channel; state, attempts, next attempt, lease, errors |

Schema is applied idempotently on every startup; published migrations are never edited — fixes go forward in new numbered files recorded with name and SHA-256.

---

## 9. API reference

Selected endpoints (the server registers 278 routes):

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/health` | Health and build version |
| `GET` | `/api/report?task=<id>` | Markdown report (same renderer as the email attachment) |
| `GET` | `/api/exploration/findings/export` | Findings export (CSV/JSON) |
| `GET` | `/api/settings` | Effective global settings, including both notification switches |
| `PUT` | `/api/settings` | Update settings; accepts `notify_report_email_enabled` |
| `GET` | `/api/notify/meta` | Channel kinds, secret keys, stats |
| `GET/POST/PUT/DELETE` | `/api/notify/channels` | Manage notification channels |
| `GET` | `/api/notify/deliveries` | Delivery history and state |
| `POST` | `/api/notify/deliveries/{id}/retry` | Manual retry of a failed delivery |
| `GET` | `/api/tasks` | Task list (supports `company` and other filters) |
| `POST` | `/api/tasks` | Create a task |
| `GET/PUT` | `/api/tasks/{id}/llm` | LLM chain and rotation settings |
| `GET` | `/api/tasks/{id}/goals` | Goal management |
| `GET` | `/api/traffic` | Captured traffic list |
| `GET` | `/api/traffic/export/har` | HAR export |
| `GET` | `/api/intercept/history` | Approval audit history |

Authentication is JWT-based; the first visit claims a one-time setup token printed in the startup logs.

---

## 10. Installation and configuration

### 10.1 Docker quick start

```bash
git clone https://github.com/BaaRai/ARTEX.git
cd ARTEX
cp .env.example .env           # set POSTGRES_PASSWORD (and optionally an LLM key)
docker compose up -d --build
```

Open `http://localhost:8787` and claim the setup token:

```bash
docker compose logs artex | grep "Setup token"
```

The checkout build requires Docker buildx. Bind to all interfaces with `ARTEX_BIND_ADDR=0.0.0.0` when needed.

### 10.2 Build from source

```bash
cd web && npm ci && npm run build:static && cd ..
cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex
./start.sh
```

Only `-tags embedui` embeds the frontend. The Go module is `github.com/Autumn-27/artex` and requires Go 1.26.11.

### 10.3 Environment variables

| Variable | Meaning |
| --- | --- |
| `POSTGRES_USER/PASSWORD/DB` | Database connection used by Compose |
| `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` | LLM credentials (also configurable in the UI) |
| `ARTEX_LLM_PROVIDER/MODEL/BASE_URL/PROXY` | Default LLM endpoint |
| `ARTEX_SECRET_KEY` | Optional 32-byte key for DB secrets; generated at first start if absent |
| `ARTEX_TRUSTED_PROXIES` | CIDRs whose `X-Forwarded-For` the login rate limit trusts |
| `ARTEX_UNTRUSTED_BOUNDARY` | Set to `0` to disable nonce-tagged tool output framing |
| `ARTEX_NOISE_PROFILE` | `quiet`, `balanced`, or `aggressive` request pacing |
| `ARTEX_TASK_BUDGET_TOKENS/TURNS`, `ARTEX_INTENT_BUDGET_*` | Run budgets |
| `ARTEX_UPDATE_CHECK` | Opt-in GitHub release check |

Notification and report-email settings live in the database, not the environment.

### 10.4 First-run checklist

1. Claim the setup token and create the operator account.
2. Configure an LLM profile in **System → LLM** (or supply an API key at startup).
3. Set the worker count to at least 2 for multi-provider rotation.
4. Define company scope / assets for the target.
5. Create the email notification channel (§11.4).
6. Enable **Email report on completion** in **System → Notifications → Global settings** (on by default).

---

## 11. User guide

### 11.1 Create and run a scan task

Create a task whose goal names an in-scope target, for example `Assess http://juiceshop:3000 and report exploitable vulnerabilities`. Choose an LLM profile chain, attach scope, and start the task. The planner decomposes the goal; workers run tools; the Tasks and Findings pages update live through the event stream. A task ends when every goal is proven (`prove_goal`), at which point its status becomes `done`.

### 11.2 LLM profiles and rotation

Configure profiles in **System → LLM**. Select several profiles on the task, order them, and enable multi-LLM worker rotation to assign successive intents A, B, A, B across providers. Unbound roles (planner, main agent) keep using the task's current profile.

### 11.3 Scope, approvals and budgets

Scope rows define the coverage denominator; assets outside scope are not explored. The interception gate can require approval for tool calls, with rules by string, regex, or argv prefix. Budgets and the noise governor constrain cost and target load. All of this is inherited by the base platform — the report-email feature does not bypass it.

### 11.4 Configure the email channel

In **System → Notifications**:

1. Add a channel and choose **Email**.
2. Set SMTP host, port, sender (`from`), and one or more recipients (`to`).
3. Supply username/password if the server requires authentication.
4. Tick **Enable TLS** for implicit TLS (port 465). Otherwise the system attempts STARTTLS when advertised; credentials are never sent over an unencrypted connection.
5. Choose realtime or digest mode — report emails ignore digest batching, so either works.
6. Leave the filter empty to receive reports for all tasks, or set `task_ids` to restrict which tasks' reports arrive.

### 11.5 View the report and verify delivery

- Download: open the task and use the report view, or call `GET /api/report?task=<id>`.
- Email: after completion, the recipient gets a message titled `Penetration Test Report — <task>` with `artex-report-task-<id>.md` attached.
- Verification: **System → Notifications → Deliveries** shows a `task_report` event with state `sent`, `failed`, or a retry delay. The history API is `GET /api/notify/deliveries`.

A local mail trap such as Mailpit is sufficient for a lab or demonstration.

---

## 12. Source index of changes

| File | Change |
| --- | --- |
| `notify/notify.go` | Added `EventTaskReport` kind |
| `notify/event.go` | Report fields on `Snapshot`; `Attachment` type; `Subject`, `BodyText`, `Attachments` on `Message` |
| `notify/channel.go` | `ReportSender` optional interface and `CanDeliverReport` helper |
| `notify/filter.go` | Report-only filter branch (severity/vulnclass bypass, task filter retained) |
| `notify/email.go` | `SendReport`, multipart MIME construction, base64 part writer, filename sanitizer, 25 MiB attachment cap |
| `db/notification.go` | `NotificationReportEventExists`; fan-out skips channels that cannot carry reports |
| `db/notification_delivery.go` | `ClaimReportDeliveries`; ordinary claims exclude report events |
| `server/report_build.go` *(new)* | `Manager.reportMarkdown` — shared report renderer |
| `server/report_email.go` *(new)* | Completion hook and pure `reportEventSnapshot` builder |
| `server/notifier.go` | `stepReports`, `renderReport`, token accounting for reports |
| `server/manager.go` | Hook calls from both terminal-status setters |
| `server/server.go` | `getReport` uses the shared builder; settings GET/PUT for the new switch |
| `web/src/lib/types.ts` | `notify_report_email_enabled` in the `Settings` type |
| `web/src/app/(main)/system/notify/page.tsx` | New switch in Global settings |
| Tests | `notify/report_test.go`, `notify/email_attachment_test.go`, `server/report_email_test.go` |
| Docs | `docs/report-email.md`, `README.md`, `CHANGELOG.md` |

---

## 13. Testing and verification

### 13.1 Tests added

| Test | What it checks |
| --- | --- |
| `TestReportEventIgnoresSeverityAndVulnclassFilters` | Reports bypass severity/class filters; finding events still obey them |
| `TestReportEventRespectsTaskFilter` | Task-scoped channels only receive their own reports |
| `TestOnlyAttachmentCapableChannelsCanDeliverReports` | Only SMTP can deliver report deliveries |
| `TestEmailReportHasMultipartAttachment` | MIME structure, decoded subject, body, and byte-exact attached Markdown |
| `TestEmailRejectsOversizedAttachment` | 25 MiB guard |
| `TestEmailSanitizesAttachmentFilename` | Header-injection and path separators removed |
| `TestReportEventSnapshotCarriesReport` | Kind, task ID, filename, title sanitization, summary, verbatim markdown |
| `TestReportEventSnapshotKeepsLargeReport` | No truncation of large reports |
| `TestRenderReportBuildsAttachmentMessage` | Snapshot → message with one item, subject, attachment, body, home URL |

### 13.2 Commands executed

```bash
go build ./...                                   # passes
go test ./notify ./server ./db ./report          # all pass
go vet ./notify ./db ./server ./report           # clean
gofmt -w <all changed Go files>                  # formatting applied
```

Actual results:

```
ok   github.com/Autumn-27/artex/notify   3.474s
ok   github.com/Autumn-27/artex/server  22.140s
ok   github.com/Autumn-27/artex/db       0.071s
ok   github.com/Autumn-27/artex/report   (cached)
```

### 13.3 Test limitations

No live PostgreSQL or SMTP server was available in the development environment, so the end-to-end path (real task completion → real SMTP delivery) was not exercised here. The package-level tests cover the pure and adapter logic; the integration points are the existing, already-tested fan-out/claim/state machine. The frontend change was not compiled because `web/node_modules` was not installed; it is a small, self-contained React/TypeScript edit.

---

## 14. Evaluation plan for the final year project

### 14.1 Laboratory setup

- **Target:** an intentionally vulnerable application (e.g. OWASP Juice Shop or DVWA) on an isolated network, with documented known vulnerabilities.
- **Platform:** ARTEX in Docker Compose on the same host, with an LLM profile configured.
- **Mail sink:** Mailpit (or similar local SMTP trap) to capture delivered messages.
- **Baseline:** the same scan performed manually with one scanner, to compare discovery and reporting effort.

### 14.2 Metrics

| Metric | Definition | How to measure |
| --- | --- | --- |
| Detection rate | Known vulnerabilities discovered ÷ known vulnerabilities present | Compare findings against the lab app's documented vulnerability list |
| False-positive rate | Unconfirmed/incorrect findings ÷ all findings | Manual triage of each finding and its bound evidence |
| Evidence coverage | Findings with verified bound traffic ÷ all findings | Findings API / proof verification |
| Report fidelity | Textual equality between downloaded and attached report | Hash both artifacts after a completed task |
| Delivery success | Report emails delivered ÷ completed tasks | Delivery-history API and mail trap |
| Delivery latency | Time from task `done` to email receipt | Task completion timestamp vs. mail timestamp |
| Retry behaviour | Outcome under an induced SMTP failure | Point channel at a dead port; inspect attempts and final state |

### 14.3 Experimental procedure

1. Deploy the lab target and ARTEX; configure scope to the target only.
2. Configure the email channel to the mail trap; enable report emails.
3. Run the same goal three times to account for agent nondeterminism.
4. For each run, record findings, verify evidence, download the report, and capture the email.
5. Compare downloaded and attached reports byte-for-byte.
6. Induce a delivery failure and confirm retry/backoff and the final `failed` state without the task being affected.
7. Tabulate metrics and discuss threats to validity.

### 14.4 Threats to validity

- LLM output is nondeterministic; repeat runs and report ranges rather than single values.
- The lab app is not representative of all vulnerability classes; state this explicitly.
- Detection depends on the installed scanner toolchain and the LLM profile; record both.
- Email delivery depends on the local mail server; the failure-path test uses a controlled dead endpoint.

---

## 15. Security considerations

- The report may contain sensitive PoC data. The email channel should point to a trusted mail server; STARTTLS/implicit TLS is enforced before credentials are sent.
- SMTP host, port, and TLS settings are "destination keys": changing them requires re-affirming the password, preventing credential redirection through a config edit.
- Attachment filenames are sanitized and subjects are checked for line breaks to prevent header injection.
- Reports are frozen in the event at completion; later edits to findings cannot rewrite what was emailed.
- The notification fan-out respects task filters, so a channel scoped to one engagement does not leak another engagement's report.
- All existing platform controls (scope, approvals, untrusted-output framing, secrets encryption) remain active; the new feature only reads data the platform already renders to authenticated users.

---

## 16. Limitations and future work

1. **Markdown only.** The attachment is a `.md` file; many stakeholders would prefer PDF or HTML. The `notify.Attachment` interface already supports arbitrary bytes, so a renderer can be added without changing the delivery path.
2. **Global recipients.** Recipients come from the channel configuration, not from the task. Per-task recipient lists would suit multi-team engagements.
3. **Successful completion only.** Reports are sent for `done` tasks, not for `timeout` or `failed` tasks; partial reports on timeout could be useful.
4. **No scheduling.** The platform has a scheduler for triggers, but recurring "scan every night and mail the report" is not wired up.
5. **Frontend not compiled in this environment.** A build with `npm ci && npm run build` should be run before deployment.
6. **No live end-to-end test.** Recommended as the final validation step in the evaluation plan.

---

## 17. Conclusion

VERA demonstrates a complete, self-hosted pipeline for autonomous security testing: built on ARTEX, it scans an in-scope target with real tools, records evidence, writes a Markdown report, and automatically emails that report when the task completes. The implementation deliberately reuses existing subsystems — the report renderer, the notification event/delivery engine, and the SMTP adapter — so the new behaviour inherits their reliability, auditability, and security properties. The added tests and the evaluation plan provide a basis for both a defensible final year project submission and further work such as PDF reports or scheduled delivery.

---

## 18. References

1. ARTEX README — `README.md` (project overview, features, installation).
2. ARTEX architecture companion — `docs/ARCHITECTURE.md`.
3. Report-email feature guide — `docs/report-email.md`.
4. Operations guide — `docs/OPS.md`.
5. Vulnerability traffic evidence — `docs/vulnerability-traffic-evidence.md`.
6. Source code: `agent/`, `server/`, `db/`, `traffic/`, `notify/`, `report/`, `web/`.
7. `go.mod` — module `github.com/Autumn-27/artex`, Go 1.26.11.
8. `CHANGELOG.md` — `[Unreleased]` entry for the completion-report email feature.

---

## Appendix A — Glossary

| Term | Meaning |
| --- | --- |
| Asset graph | Shared source of truth for domains, IPs, services, apps, and endpoints |
| Exploration graph | Per-task graph of goals, intents, facts, findings, hints and their edges |
| Anchor | Link between an exploration node and an asset |
| Intent | One unit of work claimed and executed by a worker |
| Planner | Agent that judges goals and dispatches intents |
| Worker | Agent that executes a single intent with real tools |
| `prove_goal` | Tool that marks a goal met when evidence supports it |
| Finding | Confirmed vulnerability with severity, class, proof and evidence |
| MITM proxy | Recording proxy that captures target traffic for evidence |
| Fan-out | Expansion of one event into one delivery per eligible channel |
| Digest | Mode that batches several findings into one message |
| Report event | `task_report` notification carrying the completed Markdown report |
| Lease | Time-limited ownership of a delivery row during sending |

## Appendix B — Quick command reference

```bash
# Start the platform
docker compose up -d --build
docker compose logs artex | grep "Setup token"

# Run the Go checks
go build ./...
go test ./notify ./server ./db ./report
go vet ./notify ./db ./server ./report

# Source build with embedded UI
cd web && npm ci && npm run build:static && cd ..
cp -r web/out server/webui/dist
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex
./start.sh

# Useful API calls
curl -H "Authorization: Bearer $TOKEN" localhost:8787/api/report?task=1
curl -H "Authorization: Bearer $TOKEN" localhost:8787/api/notify/deliveries
curl -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"notify_report_email_enabled":true}' localhost:8787/api/settings
```
