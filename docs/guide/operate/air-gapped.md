# Air-gapped install

KubeBound needs **no internet access** to run: no CDN, no web fonts, no telemetry, no update check. The UI, fonts, this
documentation and the examples are inside the image. Every release is checked by starting the image with no network
at all and loading its UI.

What does come from outside is what **you** deploy: app images and Helm charts. This page lists what to provide.

## Moving the image in

On a machine with internet access:

```bash
docker pull kubebound/kubebound:<version>
docker save kubebound/kubebound:<version> -o kubebound-<version>.tar
```

Copy the file into the site, then:

```bash
docker load -i kubebound-<version>.tar
docker tag kubebound/kubebound:<version> registry.example.local/kubebound/kubebound:<version>
docker push registry.example.local/kubebound/kubebound:<version>
```

Use that image name in the manifest; the [Storage](../apps/storage.md) helper pods use the same image by
themselves. Building the image yourself also needs internet (or internal mirrors for base images, npm, Go modules
and Alpine packages); running it does not.

## What the site provides

| Need | How |
|---|---|
| KubeBound image | the internal registry (e.g. Nexus or Harbor) |
| PostgreSQL (optional) | an internal image, or an existing database server |
| App images | name internal images in templates, or set a registry mirror on the nodes (containerd / CRI-O) |
| Helm charts | an internal https or OCI chart mirror in the template's repository, or **Upload chart (.tgz)** under *Build → Helm charts* |
| Templates from Git | an internal Git server |
| Login | internal LDAP / Active Directory and/or OIDC (e.g. Keycloak) |
| Internal CA | certificates in `EXTRA_CA_DIR` (ConfigMap `kubebound-ca` mounted at `/etc/kubebound/ca`) |
| AI assistant (optional) | a model server inside the network |

## The examples

The built-in examples pull public images and charts. All of them run as non-root and meet Pod Security
`restricted` (and OpenShift `restricted-v2`), so only their sources need to be inside the network.

| Example | Images | Chart |
|---|---|---|
| VS Code (code-server) | `docker.io/codercom/code-server:4.99.4` | — |
| PostgreSQL | `docker.io/library/postgres:17-alpine`, `:16-alpine` | — |
| Redis | `docker.io/library/redis:7.4-alpine` | — |
| S3 object storage | `docker.io/rustfs/rustfs:1.0.4` | — |
| Run a container image | `docker.io/nginxinc/nginx-unprivileged:1.27-alpine` (form default) | — |
| Web application | `docker.io/nginxinc/nginx-unprivileged:1.28-alpine`, `:1.29-alpine` | — |
| Scheduled job | `docker.io/library/busybox:1.37`, `docker.io/library/alpine:3.22` | — |
| Jupyter Notebook (GPU) | `quay.io/jupyter/minimal-notebook:latest` | — |
| PostgreSQL (Helm) | `docker.io/bitnamilegacy/postgresql`, `docker.io/bitnamilegacy/postgres-exporter` (tags from the chart) | `oci://registry-1.docker.io/bitnamicharts/postgresql` 16.7.4 |
| podinfo (Helm demo) | `ghcr.io/stefanprodan/podinfo:6.7.1` | `https://stefanprodan.github.io/podinfo`, `podinfo` 6.7.1 |

**Images:** copy them into the internal registry and set a registry mirror on the cluster nodes, so the examples
work unchanged. The mirror sends pulls for `docker.io`, `quay.io` and `ghcr.io` to the internal registry:

| Cluster | Where |
|---|---|
| RKE2 / K3s | `/etc/rancher/rke2/registries.yaml` (K3s: `/etc/rancher/k3s/registries.yaml`) on every node, then restart the `rke2-server` / `rke2-agent` (or `k3s`) service |
| containerd | `/etc/containerd/certs.d/docker.io/hosts.toml` (one folder per registry), then restart containerd |
| CRI-O | `[[registry.mirror]]` under each `[[registry]]` in `/etc/containers/registries.conf` |
| OpenShift | an `ImageTagMirrorSet` (the examples use tags, not digests) |

RKE2 / K3s example (`nexus.example.local:9000` stands for your registry):

```yaml
mirrors:
  docker.io:
    endpoint: ["https://nexus.example.local:9000"]
  quay.io:
    endpoint: ["https://nexus.example.local:9001"]
  ghcr.io:
    endpoint: ["https://nexus.example.local:9002"]
```

Without a node mirror, change the image names in the cloned template (and in the catalog item's form options).

**Charts:** upload the chart file under *Build → Helm charts* (**Upload chart (.tgz)**), or point the cloned template's
repository at an internal https or OCI chart mirror.

## Upgrades

The same way: move the new image in, push it, change the image tag. See [Upgrades](upgrades.md).
