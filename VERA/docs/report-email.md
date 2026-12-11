# Email the final report when a scan completes

ARTEX already renders a Markdown report for every task (`GET /api/report?task=<id>`)
and already has an SMTP notification channel. This feature connects the two:
when a task reaches `done`, the report is rendered once and queued as an email
with the full report attached.

## What happens

1. A task settles into `done` (last goal proven, direct-injected frontier
   drained, or timeout settlement). `Manager.queueReportEmailOnCompletion`
   runs from `SetTaskStatus` / `SetTaskStatusGuarded`, so every completion path
   is covered.
2. `reportMarkdown` renders the report with the same code the download endpoint
   uses. The Markdown is stored in a `notification_events` row of kind
   `task_report` (with `finding_id = 0`, because a report is not a finding).
   A database guard allows **one report event per task**, even across restarts.
3. The existing `Notifier` fans the event out to enabled channels, claims the
   delivery, and sends it. Task-report events bypass severity/vulnclass filters
   (they have no meaning for a report) but still respect a channel's `task_ids`
   filter. They are never folded into a digest.
4. Only channels that implement `notify.ReportSender` receive reports. Today
   that is SMTP email; chat webhooks are marked failed with an explicit reason
   rather than receiving a fake "vulnerability" containing the whole report.
5. The email has a short plain-text body and an attached Markdown file named
   `artex-report-task-<id>.md`. Delivery uses the existing TLS/STARTTLS path,
   dial guard, token bucket, retry backoff (3 attempts) and `/api/notifications/deliveries`
   history (`GET /api/notify/deliveries`).

## Setup

1. In **System → Notifications**, add an **Email** channel with your SMTP host,
   port, sender, recipients, and credentials. Set `tls` for implicit TLS (port
   465); otherwise STARTTLS is used when the server advertises it. Credentials
   are never sent over an unencrypted connection.
2. Run a task against an in-scope target. When it completes, the report email is
   delivered within the notifier's 3-second tick.
3. Check **System → Notifications → Deliveries** for the `task_report` event
   and its state (`sent`, `failed`, or a retry delay).

## Settings (via the settings API or `settings` table)

| Key | Default | Meaning |
| --- | --- | --- |
| `notify_enabled` | `true` | Master kill switch for all notification delivery, including reports. |
| `notify_report_email_enabled` | `true` | Turns completion-report emails off without disabling finding alerts. |

## Demo

1. Start the stack (`docker compose up -d --build`) and claim the setup token.
2. Configure an LLM profile in **System → LLM**, then add the SMTP email channel
   as above. A local mail trap such as Mailpit is enough for a lab demo.
3. Create a task with a single goal naming an in-scope vulnerable target
   (for example a local Juice Shop instance) and start it.
4. Once the planner proves the goal, the task becomes `done`. Within one
   notifier tick the email arrives with `artex-report-task-<id>.md` attached;
   the delivery history shows a `task_report` event in `sent` state.
5. To demonstrate the safety paths, point the channel at a dead SMTP port:
   the delivery moves through retry delays to `failed`, and the task itself
   still remains `done`.

## Design notes

- The report is a point-in-time artifact: its Markdown is frozen in the event
  at completion time. Editing a finding later cannot rewrite what was emailed.
- Failures are best-effort. A broken mail server, an oversized report, or a
  report-generation error is logged and never turns a finished task into a
  failed one. Delivery failures are visible in the delivery history and retried
  according to the existing policy.
- Attachments larger than 25 MiB are rejected as permanent failures rather than
  retried; most mail gateways would reject them anyway.
