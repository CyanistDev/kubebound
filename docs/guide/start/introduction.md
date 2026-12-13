# What KubeBound is

![KubeBound](../../images/kubebound-poster.jpg)

KubeBound is a self-service catalog for Kubernetes. People who know Kubernetes prepare **catalog items** — a
database, a notebook, a web app, a GPU workspace — and everyone else deploys them by filling in a short form. Nobody
needs `kubectl`, YAML or cluster access to get a working app, and the platform team still decides exactly what can
be deployed, where, how big and for how long.

## The idea in one picture

```
 Platform team                       KubeBound                          Everyone else
 ─────────────                       ─────────                          ─────────────
 writes a TEMPLATE  ──►  builds a CATALOG ITEM with a FORM  ──►  fills in the form, presses Deploy
 (Kubernetes YAML       (what the user is asked, what is            │
  or a Helm chart)       fixed, what is random, who may use it)      ▼
                                                                   an APP: running objects in a
                                                                   namespace, with status, logs,
                                                                   links and its own lifetime
```

- A **template** is plain Kubernetes YAML (or an unchanged Helm chart plus a values file) with a few `${{ … }}`
  placeholders in it.
- A **catalog item** sits on one version of a template. It says which placeholders are asked in the form and how
  they are shown ("1 GPU slice, 18 GB" instead of `nvidia.com/mig-1g.18gb: 1`), which are fixed, and which are
  generated (passwords, names). It also says who may deploy it, on which clusters, for how long, and whether
  someone has to approve it first.
- An **app** is one deployment of a catalog item. It belongs to the person who deployed it, who can watch it,
  change it, pause it, share it and delete it.

## What you can do here

| You are | You can |
|---|---|
| Any signed-in user | browse the catalog items you were given, deploy apps, see and manage your apps and apps shared with you, ask for approval, use the AI assistant (when it is switched on) |
| Template or catalog-item creator | also write templates and build catalog items and their forms |
| API user | also create API keys and use the REST API from scripts |
| Full admin | everything, plus users and roles, login methods, quotas, lifecycle rules, clusters, settings, backups and the audit log |

The menu only shows what your role allows, and so does this documentation: you see the pages that apply to you.

## Words used in KubeBound

| Word | Meaning |
|---|---|
| **Catalog** | the list of catalog items you may deploy |
| **Catalog item** | something you can deploy, with its form (called *SKU* in the API) |
| **App** | one deployment of a catalog item; it lives in its own namespace |
| **Owner** | the person an app belongs to (at first, whoever deployed it) |
| **Lifetime** | how long an app may run before it is paused or deleted; you can extend it within limits |
| **Quota** | how much CPU, memory, storage, GPUs and how many apps you may use in total |
| **Approval** | some catalog items need a yes from an approver before anything is created |
| **Cluster** | a Kubernetes cluster KubeBound deploys to; a catalog item may offer more than one |

## Safe by design

Everything KubeBound deploys passes the same checks first: only allowed kinds of objects, everything inside the
app's own namespace, never overwriting objects that belong to someone else, Pod Security on new namespaces, and a
server-side dry-run before anything is created. Secrets such as generated passwords are stored encrypted and shown
only to people allowed to see them; every change is written to the audit log.

KubeBound also works without internet access: the app, its fonts, this documentation and the examples are all
inside it.

## Where to go next

- New here? Deploy something: [Your first app](first-app.md).
- Everything about the deploy form: [Catalog and deploy](../apps/deploy.md).
- Looking after your apps: [My apps](../apps/my-apps.md).
