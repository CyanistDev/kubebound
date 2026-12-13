# Writing templates

A template is the Kubernetes side of a catalog item: a set of YAML files with placeholders, a namespace rule and a
few safety settings. This page covers the editor, files, the namespace, the safety rules and how quotas read your
YAML. The placeholder syntax itself is on [Placeholder language](placeholders.md); Helm charts on
[Helm templates](helm.md).

## The editor

![The template editor](../../images/template-editor.png)

| Part | What it is for |
|---|---|
| File tabs (above the editor) | one file per resource; **+ New file**, rename, reorder with the arrows, delete |
| Editor (left) | YAML with placeholders |
| **Live check** tab (right) | problems with file and line, the variables found, and the sample render: a tab per file with a green ✓ or red ✕, plus **All** for the whole render. A file with a problem still shows what it renders to, broken YAML included. The sample shows the file open in the editor; while you type, only that file is checked again. Any other tab can still be opened |
| **Reference** tab | the template language in sections (Values, Built-in, Random, Filters, if / for, Conditions, Patterns), each line with a **Copy** button and a short explanation; the search looks through all sections |
| **Settings** tab | name, description, tags, engine, namespace, Pod Security, allowed kinds |
| **Access & versions** tab | who may edit, and the published versions |
| **Save draft** | keeps your working copy; catalog items still use the last published version |
| **Save & publish** | makes a new version that catalog items can move to |

Problems that would stop a publish are listed in a red box above the editor (*Fix before publishing*).

## Files

A YAML template is a set of **files**, one per resource: `secret.yaml`, `deployment.yaml`, `service.yaml` …

- **+ New file** starts empty or from a skeleton (Deployment, Service, ConfigMap, Secret, PVC).
- Files are rendered **in order** and applied together; reorder them with the arrows.
- A file may hold several documents separated by `---`.
- Each file is checked on its own, so messages name the file and line. An `if … end` or `for … end` block must
  start and end in the same file; to make a whole file optional, wrap it in `${{ if var.x }} … ${{ end }}`.
- Older templates with one long YAML open as `manifests.yaml`; **Split into files** makes one file per resource and
  keeps `if` / `for` blocks together.

## Namespace

Every app lives in its own namespace. The template's **Namespace** setting is a placeholder too, usually
`${{ var.namespace }}` with a *Random* variable (prefix such as `notebook-`, *must be a free name* = `namespace`).

![Template settings](../../images/template-settings.png)

- With **Create the namespace (and remove it with the app)** on, KubeBound creates it and deletes it with the app.
- Every namespaced object is put into this namespace; a different namespace written in the YAML is an error.
- Putting apps into an **existing** namespace (create off) is for admins only.

## Pod Security

Every namespace KubeBound creates gets a Kubernetes Pod Security level (setting **Pod security**):

| Level | Allows |
|---|---|
| `baseline` (default) | normal apps: no privileged pods, no hostPath, no host network |
| `restricted` | also non-root only and no extra capabilities — the best choice when your images allow it |
| `privileged` | anything (for example hostPath volumes); **admins only** |

For `restricted`, every pod needs `runAsNonRoot: true` and `seccompProfile: RuntimeDefault`, and every container
`allowPrivilegeEscalation: false` and `capabilities: { drop: [ALL] }`. The built-in examples all use it; copy their
`securityContext` lines.

## Safety rules

Checked before every deploy and every change:

- **Allowed kinds** only. The default list: Deployment, StatefulSet, Service, Ingress, ConfigMap, Secret,
  PersistentVolumeClaim, ServiceAccount, Role, RoleBinding, Job, CronJob, NetworkPolicy, HorizontalPodAutoscaler,
  PodDisruptionBudget. Narrow it per template under **Allowed kinds**.
- **Cluster-scoped kinds** (for example a PersistentVolume for `hostPath` or static NFS) must be listed under
  **Allowed cluster-scoped kinds**; admins only.
- Objects that already exist and were **not created by this app are never overwritten**.
- A **server-side dry-run** runs first; its errors are shown before anything is created.
- Storage is up to you: any StorageClass, static PVs, NFS or hostPath. Volumes are kept on delete unless the user
  chooses otherwise.

## Quotas count what you ask for

Admins can limit CPU, memory, GPUs, storage and the number of apps per user or group. KubeBound counts each app from
its **rendered** objects: per container the larger of `requests` and `limits`, times `replicas`, plus PVC sizes.

- **Set `resources` on every container** — a container without them counts as 0.
- GPUs and other devices count by resource name, e.g. `nvidia.com/gpu: 1` or `nvidia.com/mig-1g.10gb: 1`.
- Init containers count like in Kubernetes: the larger of the biggest init container and the sum of the others.

A good pattern is a size option whose value is a YAML snippet with matching requests and limits — see
[Placeholder language](placeholders.md#optional-line--).

## Versions and upgrades

Publishing creates version 1, 2, 3 … Catalog items stay on the version they point at until an author moves them on
(the form creator then lists any new variables that need a setting). Apps upgrade only when their owner presses
**Change / upgrade**; KubeBound then applies the difference, removes objects the new version no longer has, and keeps
all generated values.

## Clone and delete

A **built-in** template (*Built-in* badge) cannot be edited, published or deleted; clone it to change it.

**Clone** copies a template with a new name (as a draft) — useful to try a big change without touching the original.
**Delete** removes the template together with its catalog items; it is refused while apps deployed from those
items still exist (the message lists them).
