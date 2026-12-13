# Quotas and lifetime

Two kinds of limits keep a shared cluster fair: **quotas** cap how much you use in total, and a **lifetime** makes
apps go away when they are no longer needed. Both are set by your admins and the catalog item's authors; this page
explains how they affect you.

## Quotas

A quota is a maximum for the total of all apps you **own**:

| Resource | Counts |
|---|---|
| CPU | cores, e.g. `4` or `500m` (half a core) |
| Memory | e.g. `16Gi` |
| Storage | the size of all data volumes |
| Apps | the number of apps |
| GPUs and other devices | by their resource name, e.g. `nvidia.com/gpu` or a GPU slice such as `nvidia.com/mig-1g.10gb` |

Each app counts what its pods ask for: per container the larger of its request and limit, times the number of
replicas, plus the size of its volumes. Apps that are paused still count (their volumes still exist); apps with
only their volumes kept count only their storage.

### Seeing your quota

The deploy page shows it under **What you get → Quota**: how much the new app takes and how much you have left
afterwards, and whether the deploy would be refused. Changing an app is checked the same way, but only for what
the change increases.

### When you hit a limit

- Delete apps you no longer need (with *Also delete volumes* if you do not need the data), or
- choose a smaller size, or
- ask an admin to raise your quota. Quotas can be set for you, for a group you are in, or for everyone; the most
  generous group rule applies to you when no rule names you directly.

There may also be a maximum number of apps per user on top of quotas. Admins have no limits.

## Lifetime

A catalog item can give every app a lifetime, for example 7 days. The deploy page shows it before you deploy, and
**My apps** shows when each app expires.

| What you see | Meaning |
|---|---|
| Expires in 5 days | normal |
| a warning badge and **Extend** | less than three days left |
| Expired | the lifetime ended; what happened depends on the item (below) |

### Extending

Press **Extend** on the app (or in the list) and pick a new end: **+1 day**, **+7 days**, **Longest** or a date.
The longest you can choose is counted from today, so you can keep extending as long as you need the app. People you
shared the app with at *operate* level may extend it too.

### At the end of the lifetime

The catalog item decides:

- **Pause** — the app is scaled to zero, nothing is deleted. Extend it, then **Enable** to bring it back.
- **Delete** — the app and its volumes are removed. Extend in time if you still need it.

### Rules for old apps

Admins can also set general rules, for example *pause apps not changed for 60 days* or *delete apps paused for 30
days*. When a rule will hit one of your apps soon, the app shows a **Scheduled clean-up** notice with the date and
the reason, so you can change, extend or save your data first. Apps an admin has **pinned** never expire and are
not touched by these rules.
