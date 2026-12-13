# Settings and the audit log

The **System** section of the menu is for admins: an overview of the installation, its settings, and the audit log.
Clusters are on [their own page](clusters.md); backups on [Backup and restore](backup.md).

## Overview

*System → Overview* is the admin start page:

- **Set up KubeBound** — on a fresh install, the steps still open, each with a link: a cluster that answers, a
  template (start from an example), a published catalog item, an item other people than admins may deploy, and app
  URLs. It disappears once all are done.
- **Needs attention** — clusters that do not answer, requests waiting for approval, deploys that did not finish, apps
  that are unhealthy, and apps that expire soon (up to 50 each; *+N more* opens All apps). *All good* when there is
  nothing.
- Counts of apps, catalog items, templates and users, each linking to its page.

## Settings

*System → Settings* has six tabs.

### General

| Setting | Default | Meaning |
|---|---|---|
| Keep audit log entries for (days) | 365 | older entries are deleted (7–3650) |
| Keep volumes of deleted apps for (days) | 30 | kept volumes and their namespace are removed after this; `0` = forever |
| Max apps per user | 0 | apps a non-admin user may have at once (kept-volume apps not counted); `0` = unlimited |
| Optimize the database every (hours) | 24 | compacts the database and refreshes its statistics; `0` = never |
| Largest upload in Storage (MiB) | 1024 | the largest file one upload in [Storage](../apps/storage.md) may have; `0` = no limit (the volume's size still limits it) |

**Reset to defaults** fills in the defaults (save to apply). The **App URLs** card below sets the apps domain, ingress
class and TLS per cluster — see [Clusters and app URLs](clusters.md#app-urls).

### Maintenance

- **Cleanup job** runs every 5 minutes on one replica: deletes old audit entries, expired kept volumes and leftover
  rows, and applies lifecycle policies. **Run cleanup now** runs it at once and shows what it did.
- **Database maintenance** shows the last optimize run; **Optimize now** runs it at once.

### Backup & restore

See [Backup and restore](backup.md). Hidden when `BACKUP_ENABLED=false`.

### Login

LDAP and OIDC — see [Login methods](login.md).

### AI assistant

Off until set up here. Needs an OpenAI-compatible chat API with tool calling — a local model server works, and is the
way to go in an air-gapped site.

| Field | Example |
|---|---|
| Switched on | on |
| Endpoint | `http://llm.internal:8000/v1` — the base URL ending in `/v1`; not this machine (loopback) or a link-local address |
| Model | the model name the server expects |
| API key | if the server needs one; stored encrypted |
| Timeout per model call (seconds) | e.g. `120` for a slow local model |

The **Test** button sends one short request. Each question makes up to 8 model calls; one question at a time per
user. A private CA for the endpoint goes into `EXTRA_CA_DIR`. How users work with it: [AI assistant](../apps/ai-assistant.md).

### About

Version, database type and version, base URL, login methods, admin groups from the environment, extra labels,
clusters — and the **release notes** of the running version (also under *Docs → Release notes*).

## Audit log

*System → Audit log* records who did what, when and from where: logins (also failed ones), deploys, changes, deletes,
reveals of hidden values, approvals, role and setting changes, lifecycle actions (as user *system*), backups and
restores.

![The audit log](../../images/audit-log.png)

Filter by **user**, **action**, **result**, **object**, free **text** and a **from** date; **Load more** pages back.
Object and text searches cover the last 30 days unless you set **From** or tick **all time** (slower).
Secrets are never written to the log. Entries older than the retention setting are deleted by the cleanup job.
