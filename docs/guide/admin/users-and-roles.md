# Users, roles and groups

*People & rules → Users & roles* decides who may do what. KubeBound has four **roles** on top of normal users, and
gives them to users or to **groups** from your login provider. What each person may do with a single template,
catalog item or app is set on that object (its Access or Sharing tab).

![Users & roles](../../images/users-roles.png)

## Roles

| Role | May |
|---|---|
| (none) — regular user | the catalog items they were given, their own apps and apps shared with them, approvals they are asked for |
| Template creator | also create templates and edit their own and shared ones |
| Catalog item creator | also build catalog items on published templates and edit their own and shared ones |
| API user | also create API keys that act with the user's own rights |
| Full admin | everything: all apps, all items, users and roles, login, quotas, lifecycle, clusters, settings, backups, audit log; no quota limits |

## Groups

The **Groups** tab lists local groups and the LDAP/OIDC groups users brought at login (read-only: they change in
Keycloak or Active Directory).

| Action | Does |
|---|---|
| **Create group** | a local group, named `local:<name>` (letters, digits, spaces, `. _ -`) — use it like any group for roles, sharing, quotas, lifecycle rules and approvers |
| **Members** | picks the members from all users (local, LDAP and OIDC); changes apply at once, no new login needed |
| **Delete** | first shows everything the group is used for; deleting removes its memberships, roles, grants and quota rule, deletes lifecycle rules scoped to it, and takes it off approver lists |

## Giving a role

On **Role assignments**, pick the role and who gets it:

| Give to | Use for |
|---|---|
| Known group | a local group or a group someone has already logged in with, e.g. `local:ops`, `oidc:platform-team` or `ldap:Domain Admins` |
| Group by name | a group nobody from has logged in yet: choose **From** (OIDC or LDAP) and type the **Group name** exactly as the provider sends it — spaces and capitals included, e.g. `Platform Team` |
| User | one person; users appear after their first login or when created locally |

Group memberships are read at **every login**: adding someone to the group in Keycloak or Active Directory gives them
the role at their next login; removing them takes it away at their next login.

Admins can also be set without the UI: `ADMIN_GROUPS` lists groups that are always full admins (see
[All settings](../operate/configuration.md)). The **bootstrap admin** (`BOOTSTRAP_ADMIN_USER`, a local
account created at the first start) is always an admin.

## Users

The **Users** tab lists every account KubeBound knows: where it comes from (`local`, `ldap`, `oidc`), its roles, its
groups, how many apps it owns and the last login. Search by name, e-mail or group; long lists come in pages of 50.

| Action | Does |
|---|---|
| **New local user** | creates an account with a password (at least 12 characters) for people without LDAP/OIDC, or for tests |
| Disable / Enable | a disabled user cannot log in; their sessions and API keys stop at once; their apps keep running |
| Password | sets a new password for a local user, ends their sessions and lifts a block from failed logins |
| **Merge** | moves apps, grants, roles, group memberships and created templates/items to another account, then deletes this one — for someone who logged in once with LDAP and once with OIDC |
| Delete | removes an account that owns no apps (transfer or delete its apps first) |

`LOCAL_LOGIN=admin-only` lets only admins log in with a local account, so everyone else uses LDAP or OIDC.

## API keys

The **API keys** tab lists every user's keys (name, owner, read-only, expiry, last use) and lets you **Revoke** one.
Keys work only while their user is enabled and has the API user role (or is admin); removing the role stops all of
that user's keys. How users create keys is described in [API keys and the API](../apps/api.md).

## Sharing single objects

Roles say what someone may do in general. Access to one object is granted on the object itself:

| Object | Levels | Where |
|---|---|---|
| Template | edit | template → Access & versions |
| Catalog item | deploy, edit | catalog item → Access |
| App | view, operate (owner: everything) | app → Sharing |

Grants also accept groups, so a team's catalog is usually one *deploy* grant to the team's group.
