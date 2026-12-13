# Quotas

*People & rules → Quotas* limits how much each user may use **in total** over all apps they own: CPU, memory, GPUs and
other devices, volume storage, and the number of apps. Admins are never limited.

![Quotas](../../images/quotas.png)

## Rules

A rule applies to a **user**, a **group** (e.g. `oidc:gpu-users`) or **everyone (default)**, and sets limits for any
of these:

| Field | Example |
|---|---|
| CPU (cores) | `4` or `500m` |
| Memory | `16Gi` |
| GPU (`nvidia.com/gpu`) | `1` |
| Volume storage | `100Gi` |
| Apps | `5` |
| Other resources | one per line, `name=limit`, e.g. `nvidia.com/mig-1g.10gb=2` or `amd.com/gpu=1` |

`0` forbids a resource; `unlimited` lifts a limit the default rule sets. An empty field means "this rule does not
say". A **note** reminds you why the rule exists.

## How rules combine

For each resource separately:

1. the user's **own** rule wins;
2. otherwise the **most generous** rule of the groups they are in;
3. otherwise the **default** rule;
4. otherwise unlimited.

Example: default *GPU 0*, group `oidc:gpu-users` *GPU 2* → only that group can deploy GPU apps, up to two GPUs each.

## What counts

Each app counts what its rendered objects ask for: per container the larger of request and limit, times replicas
(jobs: parallelism), init containers as Kubernetes counts them, plus the size of its volumes. Paused apps still count;
apps whose volumes are kept count only storage. Containers without `resources` count 0 — make templates set them.

## When it is checked

- At **deploy**: the whole app must fit.
- At **change / upgrade**: refused only for a resource the change increases.
- At **approval**: the requester's quota must still allow it.
- Changes by people the app is shared with are checked against the **owner's** limits.

Lowering a limit does not touch running apps; it only blocks new ones and increases.

## Usage

The **Usage** tab shows, per user who owns apps, what they use against their limits — the quickest way to see who is
close to a limit before they ask.

## Max apps per user

*System → Settings → General → Max apps per user* caps the number of apps per non-admin user (kept-volume apps not
counted), on top of quotas. `0` = unlimited.
