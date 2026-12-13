<p align="center"><img src="docs/images/kubebound-poster.jpg" alt="KubeBound — admin-guided platform" width="760"></p>

# <img src="docs/images/kubebound-icon.png" alt="" width="40" align="top"> KubeBound

Self-service Kubernetes catalog for teams. Admins turn Kubernetes YAML or Helm charts into catalog items with a short
form; users fill in the form and get a running app, without writing YAML or having cluster access.

One Go binary (REST API and web UI), a bundled database or PostgreSQL, multi-cluster, runs as non-root and **works
without internet** (air-gapped). Changes per version: [CHANGELOG.md](CHANGELOG.md). Documentation: [docs/guide/](docs/guide)
(also in the app under Docs).

![Catalog](docs/images/catalog.png)

## How it works

```
 Admin                                         User
 ─────                                         ────
 1. Write a template: plain YAML with          4. Open the catalog, pick an item
    ${{ var.ram }}, ${{ random.hex(16) }},     5. Fill in the form ("GPU: 1 compute, 18 GB VRAM")
    if / for blocks (or a Helm values file)    6. Deploy: KubeBound renders, checks and applies it
 2. Make a catalog item in the form creator:   7. See status, logs, URL and outputs on the app page
    each variable becomes a dropdown, text,    8. Upgrade, share with a group, or delete it later
    number … or a fixed or random value
 3. Choose who may deploy it
```

| Word | Meaning |
|---|---|
| **Template** | Kubernetes YAML files (or an extra values file for an unchanged Helm chart) with `${{ … }}` placeholders. Versioned. |
| **Catalog item** | A template version plus the **form** (how each variable is filled), clusters, lifetime, approval and who may use it. |
| **App** | One deployment of a catalog item, owned by the user who created it. |
| **Cluster** | A Kubernetes cluster KubeBound deploys to: the one it runs in, plus any you add. |

## A quick tour

| Fill in the form | Your app |
|---|---|
| ![Deploy form](docs/images/deploy-form.png) | ![App page](docs/images/app-page.png) |

| Template (YAML or Helm) | Form creator: display name → value |
|---|---|
| ![Template editor](docs/images/template-editor.png) | ![Form creator](docs/images/form-dropdown.png) |

| Who may do what | Limits per user or group |
|---|---|
| ![Users and roles](docs/images/users-roles.png) | ![Quotas](docs/images/quotas.png) |

| Clean-up rules | Login (SSO, LDAP, local) |
|---|---|
| ![Lifecycle](docs/images/lifecycle.png) | ![Login](docs/images/login.png) |

## Features

- **Templates** for any namespaced resource, as named YAML files edited side by side with a live check, or a **Helm
  chart** (https or OCI) used unchanged with an extra values file.
- **Placeholders** — `${{ var.ram }}`, `${{ app.namespace }}`, `${{ random.hex(16) }}`, filters like `| quote`,
  optional lines (`${{ var.gpu? }}`), `if / else / end` and `for` blocks.
- **Form creator** — for each variable: text, textarea, number, toggle, dropdown, radio, checkboxes, multi-select,
  fixed, random or unset, with display names, help, checks and "show if". Friendly names, real values: the user picks
  "1 compute, 18 GB VRAM", the YAML gets `nvidia.com/mig-1g.18gb: 1`.
- **Safe deploys** — every render passes safety checks and a dry run on the cluster before anything is saved.
- **Apps** — status, events and pod logs; upgrade, change answers, disable and enable, share, transfer; deleting
  cleans up what it created, and **volumes are kept unless you choose to delete them**.
- **Outputs** — values shown on the app page after deploy (URLs, keys); sensitive ones are masked and every reveal is
  audited.
- **Approval** per catalog item (optionally only for some answers), **quotas** per user, group or everyone,
  **lifetimes** and lifecycle policies ("disable apps older than 30 days").
- **Login** — local accounts, OIDC (e.g. Keycloak) and LDAP / Active Directory; roles and local groups.
- **REST API with API keys** and a built-in API reference; **audit log**; **backup and restore**; **GitOps** sync of
  templates and catalog items; ready-made examples (PostgreSQL, Redis, S3, VS Code, Jupyter, any container image …).
- **Bundled database** (one replica, a volume at `/data`) or **PostgreSQL** for several replicas.
- **Non-root**, read-only root filesystem, Pod Security `restricted`, OpenShift.
- **Air-gapped** — UI, fonts, docs and examples are in the image; images, Helm charts and Git can come from internal
  mirrors ([offline install](docs/guide/operate/air-gapped.md)).

## Running it

The image is on Docker Hub: [`cyanistdev/kubebound`](https://hub.docker.com/r/cyanistdev/kubebound). Or build it from
this repository:

```bash
docker build -t kubebound:0.1.0 --build-arg VERSION=0.1.0 .
```

With the bundled database, one container with its data in a volume:

```bash
docker run -p 8080:8080 -v kubebound-data:/data \
  -e ENCRYPTION_KEYS=k1:<base64 of 32 random bytes> \
  -e BASE_URL=https://kubebound.example.com \
  -e BOOTSTRAP_ADMIN_PASSWORD=<first admin password> \
  cyanistdev/kubebound:0.1.0
```

For 2+ replicas use PostgreSQL: add `-e DB_TYPE=postgresql -e DATABASE_URL=postgres://…` and drop the volume.
**Keep `ENCRYPTION_KEYS` safe:** backups restore only with the same keys.

**In Kubernetes:** [deploy/kubernetes/kubebound.yaml](deploy/kubernetes/kubebound.yaml) installs one replica with the
bundled database (namespace, service account and ClusterRole, volume). Its first lines say what to fill in. To
deploy to other clusters too, [deploy/kubernetes/cluster-access.yaml](deploy/kubernetes/cluster-access.yaml) creates
the service account KubeBound uses there.

All settings are environment variables: [All settings](docs/guide/operate/configuration.md).

## Requirements

- Kubernetes 1.28+ (server-side apply)
- Nothing extra with the bundled database; or PostgreSQL 15+
- Optional: an OIDC provider, LDAP / Active Directory over LDAPS or StartTLS

## Project layout

Go backend in `cmd/` and `internal/` (one package per area: auth, authz, template, deploy, app, catalog, cluster,
quota, store …), React UI in `web/`, examples in `examples/`, in-app documentation and screenshots in `docs/`.

## License

[PolyForm Noncommercial 1.0.0](LICENSE): free to use, change and share for any noncommercial purpose (personal use,
research, education, charities, public bodies). Commercial use is not covered by this license.
Third-party parts keep their own licenses; the image lists them in `/usr/share/licenses/kubebound`.
