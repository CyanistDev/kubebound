# Install

KubeBound is one container image. It runs on Kubernetes (the usual way) or on any Docker host, with a bundled
database or an external PostgreSQL. This page covers both, and the first steps after the first start. For sites
without internet access, read [Air-gapped install](air-gapped.md) as well.

## What you need

| Need | Notes |
|---|---|
| The image | `kubebound/kubebound:<version>`, or your own registry's copy |
| Encryption keys | `ENCRYPTION_KEYS` — make them once and keep them safe ([All settings](configuration.md#encryption-keys)) |
| A public address | `BASE_URL`, e.g. `https://kubebound.example.com`; https in front of KubeBound (ingress, proxy) |
| A database | the **bundled** SQLite file (one replica) or **PostgreSQL 15+** (any number of replicas) |
| A first admin password | `BOOTSTRAP_ADMIN_PASSWORD` — the `admin` account is created at the first start |

## On Kubernetes

Start from `deploy/kubernetes/kubebound.yaml` in the KubeBound source. It contains a namespace with Pod Security
`restricted`, a service account and ClusterRole, one replica with the bundled database on a PVC, and a Service.

1. Replace `IMAGE` with your registry's image. (The [Storage](../apps/storage.md) helper pods use the same image
   by themselves; the ClusterRole lets KubeBound create and delete them and reach them through `pods/proxy`.)
2. Create the Secret — never put it in the file:

```bash
kubectl create namespace kubebound
kubectl -n kubebound create secret generic kubebound-env \
  --from-literal=ENCRYPTION_KEYS=k1:$(openssl rand -base64 32) \
  --from-literal=BOOTSTRAP_ADMIN_PASSWORD='<first admin password>'
```

3. Set `BASE_URL` in the manifest, apply it, and expose the Service with an Ingress, a Gateway `HTTPRoute`
   or an OpenShift Route. For large Storage uploads and downloads, let the proxy pass the body through without a
   size limit or buffering, and without a short read timeout; ingress-nginx, for example:
   `nginx.ingress.kubernetes.io/proxy-body-size: "0"`, `nginx.ingress.kubernetes.io/proxy-request-buffering: "off"`,
   `nginx.ingress.kubernetes.io/proxy-buffering: "off"`, `nginx.ingress.kubernetes.io/proxy-read-timeout: "3600"`,
   `nginx.ingress.kubernetes.io/proxy-send-timeout: "3600"`. Otherwise uploads stop at the proxy's limit (ingress-nginx:
   1 MB) or are stored on the proxy's disk first. KubeBound's own limit is under Settings → General.
4. Optional: a ConfigMap `kubebound-ca` with your internal CA certificates (mounted at `/etc/kubebound/ca`) for LDAPS,
   OIDC, clusters, Helm repositories and Git.

The pod runs with no fixed user id, a read-only root file system and no capabilities. Probes: startup `/healthz` (up
to 10 minutes, so long database updates are not cut off), liveness `/healthz`, readiness `/readyz`.

### More replicas

Use PostgreSQL: add `DB_TYPE=postgresql` and `DATABASE_URL` to the Secret, remove the PVC, and raise
`replicas`. Background work runs on one replica at a time. Already running on the bundled database? [Move to PostgreSQL](postgresql.md) first.

### OpenShift

Delete the `fsGroup` line (the `restricted-v2` SCC sets user, group and fsGroup itself) and expose with a Route.
Nothing else changes: the image runs as any user id in group 0.

### Rancher

Setting Pod Security labels on namespaces needs the verb `updatepsa` on `projects.management.cattle.io` — the example
ClusterRole has it. Or switch the labels off with `POD_SECURITY=false`.

## With Docker

```bash
docker run -d --name kubebound -p 8080:8080 -v kubebound-data:/data \
  -e ENCRYPTION_KEYS=k1:<base64 of 32 bytes> \
  -e BASE_URL=https://kubebound.example.com \
  -e BOOTSTRAP_ADMIN_PASSWORD_FILE=/run/secrets/admin \
  kubebound/kubebound:<version>
```

Outside Kubernetes there is no `local` cluster: add clusters under *System → Clusters*, or set
`LOCAL_CLUSTER_KUBECONFIG` (or `LOCAL_CLUSTER_SERVER` + `LOCAL_CLUSTER_TOKEN`). Each cluster needs a service account
for KubeBound: [Create the service account](../admin/clusters.md#create-the-service-account).

## Behind a proxy

- `BASE_URL` is the public https address; scheme and host always come from it, so TLS can end at the proxy.
- For real client addresses in the audit log and login limits: `USE_FORWARDED_HEADERS=true` and
  `TRUSTED_PROXIES` (e.g. the pod network's CIDR).

## After the first start

Log in as `admin` with the bootstrap password. *System → Overview* lists the remaining setup steps:

1. **A cluster** — `local` is there in Kubernetes; press **Test connection** on *System → Clusters*.
2. **Login** — connect LDAP or OIDC on *System → Settings → Login* ([Login methods](../admin/login.md)), and give
   roles to groups on *Users & roles*.
3. **App URLs** — the apps domain per cluster ([Clusters and app URLs](../admin/clusters.md#app-urls)).
4. **A first catalog item** — clone an example ([How the catalog is built](../build/building.md)).
5. **Limits** — a default quota and, if useful, lifecycle policies.

Change the bootstrap admin's password afterwards, or keep it only as the way in when LDAP or OIDC is down.

## Removing KubeBound

`kubectl delete -f kubebound.yaml` deletes KubeBound's namespace **with its database volume**. Apps in their own
namespaces keep running; delete them in KubeBound first if they should go too.
