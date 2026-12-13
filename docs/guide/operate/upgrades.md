# Upgrades

Upgrading KubeBound means running a newer image. The database updates itself at start; there is nothing to run by
hand. Every release is tested upgrading from every earlier release (0.0.3 on) on both database types.

## Before you upgrade

1. Read the **release notes** of the new version (*Docs → Release notes* shows the running version's; the new
   version's are in its `CHANGELOG.md`).
2. **PostgreSQL**: take a `pg_dump`. Each database update runs in one transaction and is rolled back on failure, but
   a dump is your way back to the old version.
3. **Bundled SQLite**: nothing to do — KubeBound copies the file itself before updating (below). A download under
   *Settings → Backup & restore* does not hurt.

## Upgrading

- **Kubernetes**: change the image tag in the Deployment and apply. The bundled database uses `strategy: Recreate`
  (one pod at a time); with PostgreSQL, a rolling update works.
- **Docker**: stop and remove the container, start the new image with the same volume and settings.

At start KubeBound applies the pending database updates, then serves. A long update on a slow disk is why the startup
probe allows 10 minutes.

## What protects you

| Case | What happens |
|---|---|
| Bundled SQLite | before updating, the file is copied to `/data/backups/pre-update-<from>-to-<to>-<time>.db` (the newest 5 are kept). If the copy fails, nothing is updated and KubeBound stops. If an update fails, the copy is put back and KubeBound stops with the reason |
| PostgreSQL | each update is one transaction; a failed one is rolled back and KubeBound stops |
| A **newer** database than this KubeBound | refused at start before anything is touched; the log names the version it needs. Start that version again |
| A backup from a newer KubeBound | refused at restore before anything changes |

**Downgrades are not supported.** To go back: restore the database from before the upgrade (the SQLite copy, or your
`pg_dump`) and run the old image.

## Checking the version

*System → Settings → About* shows the running version, the database version and which KubeBound version the database
needs at least. Scripts can ask `GET /api/v1/version` as an admin.

## Rolling back from a SQLite copy

1. Stop KubeBound.
2. Copy `/data/backups/pre-update-…db` over `/data/kubebound.db` (keep the newer file somewhere, just in case).
3. Start the **old** image.
