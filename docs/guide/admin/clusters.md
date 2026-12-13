# Clusters and app URLs

KubeBound can deploy to several Kubernetes clusters. Catalog items say which clusters they may use; users pick one in
the form when there is more than one. Clusters are managed under *System → Clusters*.

![Clusters](../../images/clusters.png)

## The local cluster

When KubeBound runs inside Kubernetes with its service account (`IN_CLUSTER=true`, the default), the cluster
it runs in is registered as **`local`** automatically. Outside Kubernetes, use `LOCAL_CLUSTER_KUBECONFIG` or
`LOCAL_CLUSTER_SERVER` + `LOCAL_CLUSTER_TOKEN`, or add clusters in the UI.

## Adding a cluster

**Add cluster**, then either:

- **Import kubeconfig** — choose a file or paste it, pick the **Context**. It must contain the data itself
  (`kubectl config view --raw --flatten`).
- **Fill in fields** — **API server URL**, **CA certificate (PEM)** (empty = trust the system CAs and
  `EXTRA_CA_DIR`), and **Login with**: *Bearer token (service account)* (recommended) or *Client certificate*.

Give it a **Name** (used by catalog items, e.g. `gpu-cluster`) and a **Display name** (what users see).
Credentials are stored encrypted.

## The service account

KubeBound needs a service account with rights to create namespaces and the kinds your templates use. Start from the
ClusterRole in `deploy/kubernetes/kubebound.yaml`: namespaces, the allowed namespaced kinds, and read access to pods,
logs and events. Add kinds there when you allow more in templates.

### Create the service account

For the cluster KubeBound runs in, the install manifest already creates it. For any other cluster (and for every
cluster when KubeBound runs in Docker), use `deploy/kubernetes/cluster-access.yaml` from the release. It creates
the namespace `kubebound`, the service account `kubebound`, the same ClusterRole as the install manifest, and a
token that does not expire. With `kubectl` pointed at that cluster:

1. Create the account and its token:

   ```
   kubectl apply -f cluster-access.yaml
   ```

2. Read the API server URL, the CA certificate and the token (a few seconds after step 1):

   ```
   kubectl config view --minify -o jsonpath="{.clusters[0].cluster.server}"
   kubectl -n kubebound get secret kubebound-token -o go-template="{{index .data \"ca.crt\" | base64decode}}"
   kubectl -n kubebound get secret kubebound-token -o go-template="{{.data.token | base64decode}}"
   ```

3. In KubeBound: **Add cluster** → **Fill in fields**, paste the URL, the CA certificate and, with **Login with**:
   *Bearer token (service account)*, the token. **Test connection** should list no missing rights.

The token is a password for the cluster: paste it straight into KubeBound (it is stored encrypted) and do not keep
it in files or chat. **New token** (the old one stops working): `kubectl -n kubebound delete secret kubebound-token`,
apply the file again and update the cluster in KubeBound. **Remove the access**: `kubectl delete -f cluster-access.yaml`.

When the URL from step 2 is not reachable from KubeBound (for example `127.0.0.1` on a local cluster), use the
address KubeBound can reach; the CA must be valid for it.

On **Rancher**, setting Pod Security labels on namespaces also needs the verb `updatepsa` on
`projects.management.cattle.io` (included in the example ClusterRole).

## Test connection

**Test connection** connects, reads the Kubernetes version and checks with access reviews whether KubeBound may do
what it needs, and lists any problem or missing rights. The list page shows the last result per cluster.

## Removing a cluster

**Remove** works only when no app runs on it any more. Catalog items that name it lose that option.

## App URLs

*System → Settings → General*, card **App URLs**, sets, per cluster, how apps are reached:

| Setting | Example | Meaning |
|---|---|---|
| Domain | `apps.example.com` | apps get `<namespace>.apps.example.com` |
| Ingress class | `nginx` | for the Ingress KubeBound adds |
| TLS | none / controller's default certificate / cert-manager ClusterIssuer | how https is served |
| Issuer | `letsencrypt` or an internal CA issuer | only for cert-manager |

A **wildcard DNS** record `*.apps.example.com` must point at the cluster's ingress controller. Catalog items with a
*Public URL*, and templates using `${{ app.host }}`, then get working addresses; without a domain those stay empty.
