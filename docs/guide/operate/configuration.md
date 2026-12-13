# All settings

KubeBound is configured with **environment variables**, read at start. A bad or missing value stops the start with a
clear message, so a typo never runs half-configured. Settings that can change at run time are in the UI instead
(*System → Settings*), and are listed at the end.

## Secrets as files

Every secret variable also accepts `<NAME>_FILE`: the value is read from that file. Use it with Kubernetes Secrets
or Docker secrets mounted as files, e.g. `BOOTSTRAP_ADMIN_PASSWORD_FILE=/run/secrets/admin`.

## Environment variables

Names before 0.0.10 started with `KUBEBOUND_` (e.g. `KUBEBOUND_BASE_URL`). They are **not read any more**: rename
them before updating, or KubeBound starts without those settings (it refuses to start while required ones such as
`ENCRYPTION_KEYS` are missing). Renamed beyond dropping the prefix: `FORWARDED_HEADERS` → `USE_FORWARDED_HEADERS`,
`INCLUSTER` → `IN_CLUSTER`, `LISTEN` → `LISTEN_ADDRESS`, `LOCAL_KUBECONFIG` / `LOCAL_SERVER` / `LOCAL_TOKEN` →
`LOCAL_CLUSTER_…`, `CA_DIR` → `EXTRA_CA_DIR`, `NAMESPACE` → `POD_NAMESPACE`, `BACKUP` → `BACKUP_ENABLED`.

| Variable | Default | Meaning |
|---|---|---|
| `DB_TYPE` | `bundled` | `bundled` = SQLite file at `DB_PATH`, **one replica only**; `postgresql` = `DATABASE_URL`, any number of replicas |
| `DB_PATH` | `/data/kubebound.db` | bundled database file (mount a volume at `/data`, owned by uid 10001) |
| `DATABASE_URL` | — | PostgreSQL DSN (secret) |
| `ENCRYPTION_KEYS` | required | `id1:base64key,id2:base64key` (32-byte keys); first encrypts new data, all decrypt. **Keep safe: backups restore only with the same keys** (secret) |
| `BASE_URL` | — | public URL (cookies, OIDC redirect); host/scheme always come from here, so TLS may end at a proxy |
| `LISTEN_ADDRESS` | `:8080` | listen address |
| `BACKUP_ENABLED` | `true` | `false` turns backup download and restore off (API 404) |
| `LOCAL_LOGIN` | `enabled` | `admin-only` hides local login for normal users |
| `BOOTSTRAP_ADMIN_USER` / `BOOTSTRAP_ADMIN_PASSWORD` | `admin` / — | first admin, created at start when no admin exists (password secret) |
| `ADMIN_GROUPS` | — | comma list of groups that are full admins, e.g. `oidc:kubebound-admins, ldap:Domain Admins` (spaces inside a name are kept) |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | — | OIDC on when the issuer is set (client secret is secret) |
| `OIDC_SCOPES` | `openid,profile,email` | add a scope only if the provider needs one for groups |
| `OIDC_GROUPS_CLAIM` / `OIDC_USERNAME_CLAIM` | `groups` / `preferred_username` | groups claim = dot path into the ID token: `groups` (Keycloak group-membership mapper), `realm_access.roles`, `resource_access.<client>.roles`; a list or one string |
| `OIDC_REQUIRE_VERIFIED_EMAIL` | `true` | `false` accepts unverified e-mails (an e-mail is still required) |
| `OIDC_PROVIDER_LOGOUT` | `true` | `false`: logging out ends only the KubeBound session, not the provider's |
| `LDAP_URL` | — | LDAP on when set: `ldaps://host:636` or `ldap+starttls://host:389`; `ldap://host:389` (no TLS) also works but sends passwords in clear text — see [Insecure LDAP](../admin/login.md#insecure-ldap) |
| `LDAP_BIND_DN`, `LDAP_BIND_PASSWORD` | — | search account (password secret) |
| `LDAP_USER_BASE`, `LDAP_USER_FILTER` | —, `(sAMAccountName=%s)` | where and how users are found |
| `LDAP_GROUP_BASE`, `LDAP_GROUP_FILTER` | —, `(member=%s)` | without a group base, groups come from `memberOf`; AD nested: `(member:1.2.840.113556.1.4.1941:=%s)` |
| `LDAP_CA_FILE` | — | extra CA for LDAPS (or use `EXTRA_CA_DIR`) |
| `LDAP_INSECURE_SKIP_VERIFY` | `false` | `true` accepts any LDAP server certificate — see [Insecure LDAP](../admin/login.md#insecure-ldap) |
| `IN_CLUSTER` | `true` | register cluster `local` from the mounted service account |
| `LOCAL_CLUSTER_KUBECONFIG` or `LOCAL_CLUSTER_SERVER` + `LOCAL_CLUSTER_TOKEN` | — | use these for `local` instead of the mounted token (token secret) |
| `POD_NAMESPACE` | own namespace in-cluster | KubeBound's namespace when not in-cluster (apps may not use it) |
| `EXTRA_LABELS` | — | `key=value,…` added to every object and namespace KubeBound creates |
| `FILES_IMAGE` | the image KubeBound's own pod runs (outside a cluster: `kubebound/kubebound:<version>`) | image of the Storage helper pods; set it only to use a different copy of the same KubeBound version (the helper program `kubebound-files` is in it) |
| `POD_SECURITY` | `true` | Pod Security labels on created namespaces; `false` = none, privileged allowed. Rancher needs verb `updatepsa` on `projects.management.cattle.io` |
| `USE_FORWARDED_HEADERS` | `false` | `true`: client address from `X-Forwarded-For` / `X-Real-IP` (only from `TRUSTED_PROXIES` if set) |
| `TRUSTED_PROXIES` | — | CIDRs of proxies/gateways whose forwarded headers are believed (right-most untrusted hop) |
| `LOGIN_LIMIT_PER_USER` / `LOGIN_LIMIT_PER_IP` | `5` / `20` | failed logins allowed in 15 minutes; `0` = off |
| `EXTRA_CA_DIR` | `/etc/kubebound/ca` | extra trusted CAs (`*.crt`) for LDAPS, OIDC, clusters, Helm repos, Git |
| `GITOPS_ALLOW_INSECURE` | `false` | test setups only: allow `git://` / `http://` repositories |
| `LOG_LEVEL` / `LOG_FORMAT` | `info` / `json` | `debug`; `text` |

## Login in the UI

Every `OIDC_*` and `LDAP_*` variable can be left out and set under *System → Settings → Login*
instead; a variable that is set wins for its field. See [Login methods](../admin/login.md).

## Encryption keys

`ENCRYPTION_KEYS` protects every stored secret (generated passwords, cluster credentials, client secrets).

- Make a key: `openssl rand -base64 32` (or `[Convert]::ToBase64String([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))` in
  PowerShell 7), and write it as `k1:<key>`.
- **Rotate**: put a new key first, keep the old one after it — `k2:<new>,k1:<old>`. New data uses `k2`; both decrypt.
- **Never lose them**: backups restore only with the same keys, and stored secrets cannot be read without them.

## Runtime settings

Stored in the database and changed under *System → Settings → General* ([Settings](../admin/settings.md)):

| Setting | Default | Meaning |
|---|---|---|
| `auditRetentionDays` | 365 | audit entries older than this are deleted (minimum 7) |
| `retainedVolumeDays` | 30 | volumes + namespace of deleted apps are removed after this many days (0 = keep forever) |
| `maxAppsPerUser` | 0 | apps per non-admin user, Retained not counted (0 = unlimited); applies on top of quotas |
| `dbMaintenanceHours` | 24 | database optimize period (0 = never); last result in settings key `db_maintenance_status` |

App URLs per cluster (domain, ingress class, TLS) are on the same page — see [Clusters and app URLs](../admin/clusters.md#app-urls).
