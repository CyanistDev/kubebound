# Catalog item settings

The **Settings** tab of a catalog item holds the rules around the form: how it looks in the catalog, where apps run,
how long they live, whether someone must approve them, and how they are reached. Who may deploy or edit it is on the
**Access** tab.

## Catalog look

| Setting | Meaning |
|---|---|
| Display name (catalog) | the card's title |
| Description | one or two sentences on the card and on the deploy page |
| Icon | an emoji or up to four characters, e.g. 🐘 |
| Category | groups items in the catalog (*Databases*, *Data science* …); users can filter by it |

## Template version

The version of the template this item uses. To move to a newer version: pick it, save, and configure any new
variables the form creator lists. Existing apps stay on their version until their owners press **Change / upgrade**.

## Clusters

The clusters apps of this item may go to. Empty = all clusters. With more than one, users pick one in the form.
Clusters are added by admins under *System → Clusters*.

## Lifetime

| Setting | Example | Meaning |
|---|---|---|
| Lifetime: default | `7d` | new apps expire after this (`12h`, `7d`, `2w`); empty = never |
| Lifetime: max | `30d` | owners can extend up to this, counted from the day they extend |
| On expiry | `disable` | `disable` scales to zero and keeps everything; `delete` removes the app **and its volumes** |

Users see the lifetime on the card and the deploy page, get an **Extend** button in the last three days, and can
bring a disabled app back after extending. Admins can pin single apps and add general rules — see
[Quotas and lifetime](../apps/limits.md).

## Approval

| Setting | Meaning |
|---|---|
| Require approval | deploys wait until an approver (or an admin) says yes |
| Approvers | groups such as `ldap:DB-Admins` or `oidc:leads`, or users as `user:<username>` |
| Only when | a condition on the answers, e.g. `var.gpu != ""` or `var.diskSize == "100Gi"`; empty = every deploy |

Nothing is created before approval. The app is then deployed as the requester, counted against their quota. The
deploy page tells users in advance whether their answers need approval and who can give it. More in
[Approvals](../apps/approvals.md).

## Public URL

Two ways to make an app reachable under `<namespace>.<apps domain>` (the apps domain, ingress class and TLS are set
per cluster by admins):

1. **Public URL: service** and **Port** (and optional **Path**): name the Service as your template renders it, e.g.
   `web` and `8080`. KubeBound adds the Ingress itself. Works for YAML and Helm templates.
2. Or write your own Ingress in the template (or Helm's `ingress.hosts`) with `${{ app.host }}`, and use
   `${{ app.url }}` in outputs.

The address shows on the app page as **Open the app**.

## Access

The **Access** tab lists who may use the item:

| Level | Allows |
|---|---|
| deploy | sees it in the catalog and can create apps |
| edit | can also change this item |

Grants go to users or groups. Groups come from your login provider (`ldap:…`, `oidc:…`); type a group's name to use
it even before anyone from it has logged in. Users appear in the list after their first login. The creator and admins can always deploy and edit.
