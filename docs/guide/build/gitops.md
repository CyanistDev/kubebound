# Templates from Git

Keep templates and catalog items in a Git repository, review changes as pull requests, and let KubeBound sync them.
Set it up under *System → GitOps*.

## Repository layout

The same layout as the examples: one folder per template, with `template.yaml` and one `item-<name>.yaml` per catalog
item. Files named `sku-<name>.yaml` (the name before 0.0.10) are not read: rename them to `item-<name>.yaml`.

```
catalog/
  redis/
    template.yaml
    item-redis.yaml
  notebook/
    template.yaml
    item-notebook-cpu.yaml
    item-notebook-gpu.yaml
```

```yaml
apiVersion: kubebound.io/v1
kind: Template
metadata:
  name: redis
  displayName: Redis
spec:
  engine: manifests
  namespace: { name: "${{ var.namespace }}", create: true }
  files:
    - name: secret.yaml
      content: |
        apiVersion: v1
        kind: Secret
        ...
```

A catalog item file has `kind: CatalogItem`, `spec.template` (name and version) and `spec.form.fields`. The easiest way to get
a correct file is to clone an example and compare.

## Settings

| Setting | Meaning |
|---|---|
| Repository URL | `https://…` only; empty = GitOps off |
| Branch | e.g. `main` |
| Folder | a folder inside the repository; empty = the root |
| Sync every (minutes) | `0` = only when you press **Sync now** |
| Access token | for private repositories; a read-only token is enough. Stored encrypted; **Remove stored token** deletes it |

## What a sync does

- **Creates** templates and catalog items that are new in Git.
- **Updates** changed ones and publishes a new template version only when something really changed.
- Lists items that are **not in Git any more** — they are never deleted automatically.
- Shows errors per file; one broken file does not stop the others.

The result lists *created*, *updated*, *unchanged* and *not in Git any more*, with the commit synced. Access (who may
deploy or edit) is still set in KubeBound, not in Git.

## Good practice

- Treat the repository as the source: edits made in the app are overwritten by the next sync of that item.
- Review with **Render YAML** in a test install before merging larger changes.
- In an air-gapped site, sync from an internal Git server.
