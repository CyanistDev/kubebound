# Troubleshooting

Common problems, what causes them, and the fix. Start with the place KubeBound already explains things: the app page
banner for app problems, *System → Overview → Needs attention* for the installation, the cluster test on
*System → Clusters*, and the audit log for who changed what.

## Apps

| Symptom | Cause | Fix |
|---|---|---|
| *Needs attention: ImagePullBackOff* | the image name is wrong, or the node cannot reach the registry | check the image in the template; in air-gapped sites use the internal registry |
| *Needs attention: CrashLoopBackOff* | the container starts and exits | **Logs** tab of the app; often a missing setting or too little memory |
| *Needs attention: Pending / Unschedulable* | no node has the CPU, memory or GPU asked for | smaller size, or more capacity; *Events* says what is missing |
| Stuck in *Deploying* | a KubeBound replica restarted during the apply | after 15 minutes it is marked *Failed*; then **Change / upgrade** retries |
| Deploy refused: *dry-run* | the cluster rejected an object (Pod Security, admission policy, wrong field) | the message names the object; fix the template or its Pod Security level |
| Deploy refused: *kind … is not allowed by this template* | the template creates a kind not on its allowed list | add it under the template's **Allowed kinds** (cluster-scoped: admins) |
| No **Open the app** button | no apps domain for the cluster, or the item has no public URL | set App URLs; set *Public URL* on the catalog item |
| The address does not answer | wildcard DNS or ingress class missing | `*.<apps domain>` must point at the ingress controller |
| *Status unknown* | the cluster did not answer the last check | *System → Clusters → Test connection* |

## Login

| Symptom | Cause | Fix |
|---|---|---|
| Login refused after several tries (HTTP 429) | the failed-login limit (5 per user and address, 20 per address, 15 minutes) | wait 15 minutes, or (local users) an admin sets a new password. Behind a proxy, set `USE_FORWARDED_HEADERS` and `TRUSTED_PROXIES`, or every user shares one address |
| OIDC: user has no roles | the groups claim is wrong or empty | check **Groups claim**; in Keycloak add a *Group Membership* mapper to the ID token |
| OIDC: login refused for an unverified e-mail | the provider does not mark e-mails verified | verify them at the provider, or switch the setting off |
| LDAP: *certificate signed by unknown authority* | the directory's CA is not trusted | put the CA into `EXTRA_CA_DIR` |
| LDAP: user found, no groups | no `memberOf`, or nested groups | set a group base and filter; for nested AD groups `(member:1.2.840.113556.1.4.1941:=%s)` |
| Login settings refused on save | a needed value is missing, or OIDC discovery failed | the message says which; the old login keeps working meanwhile |

## Installation

| Symptom | Cause | Fix |
|---|---|---|
| Exits at start with a configuration message | a missing or invalid environment value | the message names the variable — see [All settings](configuration.md) |
| Exits: database is newer | an older image was started on an upgraded database | start the newer image again (see [Upgrades](upgrades.md)) |
| Slow start, readiness fails for a while | database updates on a slow disk | the startup probe allows 10 minutes; wait |
| Pod Security label refused on Rancher | the service account lacks `updatepsa` | add the rule from the example ClusterRole, or `POD_SECURITY=false` |
| Helm template fails offline | chart or image from the internet | mirror it — see [Air-gapped install](air-gapped.md) |
| Restore refused: *keys differ* | other encryption keys than the backup's | start with the original `ENCRYPTION_KEYS` |
| AI assistant: the endpoint is refused on save | the endpoint is this machine (loopback) or link-local | use the model server's network address |

## Getting more detail

- `LOG_LEVEL=debug` logs every step; `LOG_FORMAT=text` is easier to read by eye.
- Every error the UI shows has the same text in the API response, so scripts and support see the same thing.
- The image contains `bash`, `curl` and `coreutils` for looking around inside the pod.
