# Move to PostgreSQL

An install that started on the bundled database (one replica) can move to PostgreSQL (any number of replicas)
without losing anything: users, templates, catalog items, apps, quotas, policies, settings, API keys, Helm charts
and the audit log. The command copies everything into a **new, empty** PostgreSQL database and counts every table
again, or saves nothing. The bundled file is only read, so going back is just starting on it again.

## Steps

1. Create an empty PostgreSQL 15+ database and a user that owns it.
2. Stop KubeBound (scale it to 0, or stop the container). Apps keep running on their clusters.
3. Run the copy with the same data volume, the same image version and `DATABASE_URL` (or `DATABASE_URL_FILE`):

   ```sh
   docker run --rm -v kubebound-data:/data -e DATABASE_URL kubebound/kubebound:<version> copy-to-postgres
   ```

   On Kubernetes, run the same command in a one-off pod that mounts the PVC and the Secret. It prints one line per
   table with its rows, then *Copied and checked*.
4. Start KubeBound with `DB_TYPE=postgresql`, `DATABASE_URL` and the **same `ENCRYPTION_KEYS`**. Everyone logs in
   again. Check a few apps, then raise the replicas (see [Install](install.md#more-replicas)).
5. Keep the bundled data volume until you are sure; then remove it.

## When the copy refuses

| Message | What to do |
|---|---|
| bundled database is at version X, expects Y | start this version once on the bundled database, stop it, copy again |
| already holds data | use a new, empty database (the copy never mixes data) |
| cannot be reached | check host, port, database name, user and password in `DATABASE_URL` |
| the copy is incomplete | drop the PostgreSQL database, create a new one and copy again |

Nothing the command prints contains a stored value, a password or the database address.
