# VERA — Fourth Year Project (Vulnerability Scan → Report → Email)

**VERA** stands for **Vulnerability Evidence & Report Automation**. It is built on top of ARTEX, an open-source autonomous penetration testing platform.

This folder contains everything for the project:

```
VERA Project/
├── README.md                 ← this file (how to run)
├── VERA/                     ← complete project source (with the report-email feature)
└── Documentation/
    ├── VERA-Project-Documentation.pdf   ← full project documentation (20 pages)
    ├── VERA-Project-Documentation.md    ← editable source of the documentation
    └── VERA-Project-Documentation.html  ← browser version
```

## 1. What this project does

VERA is built on ARTEX, a self-hosted, LLM-driven penetration testing platform. A planner breaks a goal into intents, workers run real security tools, and results are stored in two linked graphs (an asset graph and an exploration graph). Findings keep their evidence: captured HTTP requests/responses bound to the vulnerability they prove.

VERA extends the platform with the final delivery step:

> **When a task finishes, the same Markdown report shown in the UI is automatically emailed as an attachment.**

The pipeline is: **scan → report → email**, using the platform's existing SMTP notification channel for TLS, retries, rate limiting and delivery history.

---

## 2. Prerequisites

Choose one of the two installation paths:

| Path | Requirements |
| --- | --- |
| **A. Docker (recommended)** | Docker with the **buildx** plugin, and internet access on first build |
| **B. From source** | Go **1.26.11**, Node.js **22+**, PostgreSQL, and a C compiler-free build (`CGO_ENABLED=0`) |

An LLM is also needed for exploration: an Anthropic or OpenAI API key, an OpenAI-compatible endpoint, or a local Ollama instance.

Only scan targets you are **authorised** to test. Use an isolated lab such as OWASP Juice Shop or DVWA for the demo.

---

## 3. Option A — Run with Docker (recommended)

Open a terminal in this folder:

```bash
cd "$HOME/Desktop/VERA Project/VERA"
cp .env.example .env
```

Edit `.env` and set at least:

```env
POSTGRES_PASSWORD=change-me-please
ANTHROPIC_API_KEY=your-key-here        # or OPENAI_API_KEY, or leave blank and configure in the UI
```

Then start the stack:

```bash
docker compose up -d --build
```

- UI and API: **http://localhost:8787**
- Recording proxy: **127.0.0.1:8788**

Get the one-time setup token from the logs:

```bash
docker compose logs artex | grep "Setup token"
```

Open `http://localhost:8787`, go to `/setup`, and claim the token by setting your password. Log in with username **`ARTEX`** and that password.

To stop:

```bash
docker compose down
```

Rebuild after code changes:

```bash
docker compose up -d --build --force-recreate
```

---

## 4. Option B — Run from source

```bash
cd "$HOME/Desktop/VERA Project/VERA"

# 1. Build the frontend
cd web
npm ci
npm run build:static
cd ..
cp -r web/out server/webui/dist

# 2. Build the Go binary with the embedded UI
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex

# 3. Create a config from the example and set the PostgreSQL connection
cp config.example.json config.json
# edit config.json: database host, port, user, password, dbname

# 4. Start (the daemon script restarts the process after a backoff)
./start.sh
```

Open `http://localhost:8787` and claim the setup token printed in the terminal (`./artex` logs it at startup).

Useful flags when running the binary directly:

```bash
./artex -addr 127.0.0.1:8787 -data ./data -proxy 127.0.0.1:8788
```

Useful environment variables (see `.env.example` and `docs/OPS.md`):

| Variable | Purpose |
| --- | --- |
| `ARTEX_BIND_ADDR=0.0.0.0` | Expose the UI beyond localhost |
| `ARTEX_TRUSTED_PROXIES` | CIDRs whose `X-Forwarded-For` the login limiter trusts |
| `ARTEX_SECRET_KEY` | Fixed 32-byte key for secrets encrypted in the database |
| `ARTEX_UNTRUSTED_BOUNDARY=0` | Disable nonce-tagged tool-output framing (off by default) |
| `ARTEX_NOISE_PROFILE=quiet\|balanced\|aggressive` | Pace requests sent to targets |
| `ARTEX_TASK_BUDGET_TOKENS`, `ARTEX_INTENT_BUDGET_TURNS` | Run budgets |

---

## 5. First-run configuration

1. **LLM:** System → LLM — add a profile (Anthropic, OpenAI, compatible relay, or Ollama) and make it active.
2. **Workers:** System → Settings — set concurrent workers to **2 or more** if you want multi-provider rotation.
3. **Scope:** create a company and add the target domain/IP/app to its asset scope. Out-of-scope assets are not explored.
4. **Email channel:** System → Notifications → add an **Email** channel:
   - SMTP `host`, `port`, `from`, `to` (one or more recipients)
   - `username` / `password` if authentication is required
   - tick **Enable TLS** for implicit TLS (port 465); otherwise STARTTLS is used when the server advertises it
   - filter: leave empty for all tasks, or set `task_ids` to restrict reports to specific tasks
5. **Report emails:** System → Notifications → Global settings → keep **Email report on completion** enabled (it is on by default).

For a lab demo, point the channel at a local mail trap such as **Mailpit**.

---

## 6. Run a scan and receive the report by email

1. Create a task with a goal naming an in-scope target, e.g.
   `Assess http://juiceshop:3000 and report exploitable vulnerabilities`.
2. Start the task. The Tasks, Findings, Sessions and graph pages update live.
3. When the planner proves every goal, the task becomes **done**.
4. Within about 3 seconds (the notifier tick), the recipient gets an email titled
   `Penetration Test Report — <task title>` with `artex-report-task-<id>.md` attached.
5. Verify delivery at **System → Notifications → Deliveries**: the event kind is `task_report` and the state should be `sent`.

Download the same report directly:

```
http://localhost:8787/api/report?task=<task id>
```

Or with the API:

```bash
# Log in (default username is ARTEX) and save the token
TOKEN=$(curl -s -X POST http://localhost:8787/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"ARTEX","password":"YOUR_PASSWORD"}' | python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')

# Download the report
curl -H "Authorization: Bearer $TOKEN" \
  "http://localhost:8787/api/report?task=1" -o report.md

# Check report-email delivery history
curl -H "Authorization: Bearer $TOKEN" http://localhost:8787/api/notify/deliveries

# Toggle report emails
curl -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"notify_report_email_enabled":true}' http://localhost:8787/api/settings
```

---

## 7. Run the tests

Go 1.26.11 is required. From `VERA/`:

```bash
go build ./...
go test ./notify ./server ./db ./report
go vet ./notify ./db ./server ./report
```

Expected: all packages report `ok` and vet is silent.

The frontend change compiles with `npm ci && npm run build` inside `web/` (Node 22+).

---

## 8. Where the report-email feature lives

| File | Role |
| --- | --- |
| `server/report_build.go` | Shared report renderer used by both the API and the email path |
| `server/report_email.go` | Completion hook; builds the frozen report event (one per task) |
| `server/notifier.go` | Delivers `task_report` events as self-contained emails |
| `notify/event.go`, `notify/channel.go`, `notify/filter.go`, `notify/email.go` | Report fields, `ReportSender` interface, filter rule, MIME attachment |
| `db/notification.go`, `db/notification_delivery.go` | Event dedup, report-only claims, fan-out |
| `web/src/app/(main)/system/notify/page.tsx` | "Email report on completion" switch |
| `docs/report-email.md` | Detailed feature guide |

The full design and evaluation plan are in `Documentation/VERA-Project-Documentation.pdf` (sections 7, 13 and 14).

---

## 9. Troubleshooting

| Problem | Fix |
| --- | --- |
| `docker build` fails with `failed to parse platform` | Install the Docker **buildx** plugin, then retry |
| Cannot open the UI from another machine | Set `ARTEX_BIND_ADDR=0.0.0.0` in `.env` and restart |
| Setup token not found | `docker compose logs artex \| grep "Setup token"` |
| No email arrives | Check the channel is enabled, the recipient is valid, and `GET /api/notify/deliveries` for the error; a dead SMTP port produces retries then `failed` |
| Chat webhook shows no report | Only SMTP can carry report attachments; configure an Email channel |
| Report looks different from the UI download | It uses the same renderer; re-check that both were generated for the same task |
| Lost access to stored secrets | `ARTEX_SECRET_KEY` must stay the same across restarts; losing it loses encrypted values |
| Go build fails with a version error | Use Go **1.26.11** (`go.mod` declares it) |

---

## 10. Legal and safety note

Use this system only against systems you own or have explicit written permission to test. The platform has scope gates, approval rules and budgets for a reason — keep them enabled during demonstrations.

---

*For full architecture, requirements, implementation detail, test results and the final-year evaluation plan, see `Documentation/VERA-Project-Documentation.pdf`.*
