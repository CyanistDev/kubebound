# Backup and restore

*System → Settings → Backup & restore* (full admins) downloads everything KubeBound stores into one file, and restores
it — into the same install or a new one, with either database type.

## What a backup holds

- Every table except sessions and login failures: users, roles, groups, templates and their versions, catalog items,
  apps and their generated values, grants, quotas, policies, settings, the audit log.
- Optionally the **stored Helm charts** (*Include stored Helm charts*). Without them, downloaded charts are fetched
  again when needed, and **uploaded charts are not in the file**.
- Secrets stay as stored: passwords as hashes, other values **encrypted** with `ENCRYPTION_KEYS`.

It does **not** hold Kubernetes objects. Apps keep running in their clusters; the backup holds what KubeBound knows
about them.

## Downloading

Tick *Include stored Helm charts* if you want them, then **Download backup**. Keep the file **together with the
encryption keys**, in a safe place — but not in the same place: anyone with both can read every stored secret.

Downloading is written to the audit log.

## Restoring

1. **Choose backup file**.
2. Type `RESTORE` to confirm, then **Restore**.

The restore:

- needs the **same encryption keys** — with other keys it is refused before anything changes ("keys differ");
- refuses files that are not a backup, or come from a **newer** KubeBound;
- replaces **all** data in one transaction — anything created since the backup is gone;
- logs **everyone** out (you log in again with the restored accounts);
- does not touch Kubernetes. Apps deleted in the cluster since the backup show as missing; apps created since then
  are not known any more (their namespaces stay in the cluster).

Restore works only from a browser login session, not with an API key. Downloading works with a read-write admin
key, but not a read-only one.

## Moving from SQLite to PostgreSQL

1. Download a backup (with charts).
2. Start KubeBound with `DB_TYPE=postgresql` and `DATABASE_URL`, and the **same** encryption keys.
3. Log in with the bootstrap admin and restore the file.

## Regular backups

The download is an API call, so it can be scripted with an admin's API key (not read-only):

```bash
curl -H "Authorization: Bearer kb_…" -o kubebound-$(date +%F).json \
  "https://kubebound.example.com/api/v1/admin/backup?helmCharts=true"
```

With PostgreSQL, also take regular `pg_dump`s — and always one before an upgrade.

Turning the feature off: `BACKUP_ENABLED=false` removes the tab and the API answers 404.
