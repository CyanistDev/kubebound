# Changelog

All notable changes to KubeBound are listed here (format: Keep a Changelog). The section of the running version is
shown in the app under System → Settings → About.

## [0.1.0] — 2026-12-14

First public release, under the PolyForm Noncommercial License 1.0.0. Image: `cyanistdev/kubebound:0.1.0` on Docker Hub.

### Added

- Self-service catalog: templates (Kubernetes YAML files or a Helm chart with an extra values file) with `${{ }}`
  placeholders, catalog items with a form creator, deploys by users without cluster access.
- Safety checks on every render and a dry run on the cluster before a deploy, an upgrade or an approval request is
  saved; the item editor shows the cluster's answer, and publishing warns when the form's defaults would not render.
- Apps: status, events, logs, upgrade, answer changes, disable and enable, share, transfer, delete (volumes kept
  unless chosen).
- Approval per catalog item, quotas, lifetimes and lifecycle policies, roles and local groups, local / OIDC / LDAP
  login, API keys with a built-in API reference, audit log, backup and restore, GitOps, multi-cluster.
- Bundled database or PostgreSQL; database updates with a copy made first; a database from a newer version is
  refused.
- In-app documentation, ready-made examples, AI assistant (any OpenAI-compatible endpoint, set up by admins).
- Runs as non-root with a read-only root filesystem, Pod Security `restricted` and OpenShift; works without internet.
- Storage: browse, download (a folder as .zip), upload and delete files on your apps' volumes, through a small
  helper pod that removes itself after 2 minutes without use.
- Built-in Web app, PostgreSQL and Redis templates with a catalog item each.
- Lists you can sort by any column, with pages of 15, 25, 50 or 100 rows and a Columns menu; choices are remembered
  in the browser.
- Everything KubeBound creates in a cluster carries `app.kubernetes.io/managed-by=kubebound` and
  `kubebound.io/app-id`, so one label selector finds it.
- `deploy/kubernetes/cluster-access.yaml` and a guide for connecting other clusters with a service account.
- Length limits on names (64 characters) and descriptions (500), with a counter while you type.
