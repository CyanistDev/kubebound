# Lifecycle rules

Apps should not live forever by accident. KubeBound has three tools for that:

| Tool | Set by | Where |
|---|---|---|
| **Lifetime** per catalog item | authors | catalog item → Settings (default, max, on expiry) |
| **Policies** — general rules for old apps | admins | *People & rules → Lifecycle* |
| **Kept volumes** of deleted apps expire | admins | *System → Settings → General* |

All three run in the same background pass every **5 minutes**. **Pinned** apps are never touched by any of them.

![Lifecycle](../../images/lifecycle.png)

## Policies

A policy is "after *N* days since *something*, do *this* to matching apps":

| Field | Options |
|---|---|
| Name | what the rule is for, e.g. *students: pause after 30 days* |
| Action | **Disable (scale to 0)** or **Delete with volumes** |
| After (days) | e.g. `30` |
| Counted since | **created**, **last changed** or **disabled** |
| Warn before (days) | the grace period: apps show a *Scheduled clean-up* notice with date and reason |
| Only apps matching | catalog item name, template name, cluster, owner (username), owner's group — empty = all apps |

Typical pairs:

- *Disable apps of `oidc:students` 30 days after created*, warn 7 days before.
- *Delete apps disabled for 14 days*, warn 3 days before.

**Delete removes everything**, including volumes and the namespace KubeBound created.

### Preview and Run now

**Preview** lists the apps a policy would hit right now, with the date — use it before switching a policy on.
**Run now** runs all policies immediately instead of waiting for the next pass. Every action a policy takes is in the
audit log as user *system*, with the reason.

## Pinning

An admin can switch **Pinned** on an app's page: pinned apps never expire, policies skip them, and the app page says
*Pinned by an admin: never expires*. Use it for the few apps that must stay, rather than writing exceptions into policies.

## Kept volumes

When a user deletes an app and keeps its volumes, the namespace stays with only the volumes, and the app shows
*Volumes kept*. *System → Settings → General → Keep volumes of deleted apps for (days)* (default 30) removes them
afterwards; `0` keeps them forever.
