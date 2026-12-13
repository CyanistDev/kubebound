# My apps

**My apps** lists the apps you own and the apps others shared with you. Each one has its own page with its
status, its links and everything you can do with it.

![My apps](../../images/apps.png)

## The list

| Column | Meaning |
|---|---|
| Name | the app name; click it to open the app page |
| Item | the catalog item it was deployed from |
| Status | see below |
| Expires | when its lifetime ends; an **Extend** button appears in the last three days |
| Owner | who it belongs to |

Status is checked live, so an app shows *Needs attention* as soon as a pod starts crashing.

## Status names

| Status | Meaning |
|---|---|
| Deploying | KubeBound is creating or updating the app |
| Starting | everything is applied; pods are still starting |
| Running | everything is applied and ready |
| Needs attention | some parts are not ready; the reason is shown (for example *CrashLoopBackOff* or *ImagePullBackOff*) |
| Status unknown | the cluster did not answer the last check |
| Failed | applying the app failed; the app page says why |
| Paused | scaled to zero; data and settings are kept |
| Expired | its lifetime ended |
| Waiting for approval | a request that an approver has not decided yet |
| Rejected | an approver said no (the comment says why) |
| Volumes kept | the app is deleted, its data volumes are kept for a while |

## The app page

![An app page](../../images/app-page.png)

### Overview

- **Lifetime** — when the app expires (if it does) and the **Extend** button.
- **Getting started** — one sentence on the app's state, the address (**Open the app**) and the values the catalog
  item shows after deploy: user names, connection strings, tokens. Hidden values show as *(hidden)*; **Show hidden
  values** reveals them and writes an audit entry. Only people who may *operate* the app can reveal them.
- **Workloads** and **Pods** — each deployment or stateful set with how many replicas are ready, and each pod with
  its phase, a problem reason and restarts.
- When something is wrong, a banner on top explains it in plain words with a next step (for example that the image
  could not be downloaded and the image name should be checked).

### Events, Logs and Objects

- **Events** — the Kubernetes events of the app's objects, newest first: scheduling, image pulls, restarts.
- **Logs** — the last lines of a pod and container you pick; **Refresh** fetches new lines. Needs *operate*.
- **Objects** — every Kubernetes object the app consists of (kind, name, namespace).
- **Storage** — the app's data volumes; open one to browse, download and upload files ([Storage](storage.md)).

### Sharing

The owner can share the app with users or groups:

| Level | Allows |
|---|---|
| view | see the app, its status and its non-hidden values; browse and download files on its volumes |
| operate | also logs, hidden values, change / upgrade, pause and resume, extend; upload and delete files |

Only the owner (and admins) can delete the app, share it or give it away. **Transfer** makes another user the
owner; the app then counts against their quota.

## Changing an app

**Change / upgrade** opens the form again with your current answers. You can change answers and, when the catalog
item now uses a newer template version, upgrade to it. KubeBound applies the difference: changed objects are
updated, objects the new version no longer has are removed, and generated values (passwords, random names) are
**kept** so nothing breaks. A change that needs more quota than you have left is refused; one that needs approval
under the new answers is refused too — deploy a new app instead.

## Pausing and resuming

**Disable** scales the app to zero: deployments and stateful sets go to 0 replicas, jobs are suspended. Volumes,
settings, secrets and the namespace stay, so **Enable** brings it back exactly as it was. Paused apps still count
for your quota (their volumes are still there). An expired app must be extended before it can be enabled.

## Lifetime and extending

Many catalog items give apps a lifetime. Near the end you see a badge and an **Extend** button; pick a new date
(**+1 day**, **+7 days** or **Longest**), up to the longest the item allows. What happens at the end — pause or
delete — depends on the item. Admins can also **pin** an app so it never expires. More in
[Quotas and lifetime](limits.md).

## Deleting

**Delete** removes the app's objects from the cluster. By default **volumes are kept**: the namespace stays with
only the data volumes in it and the app shows *Volumes kept*. You (or an admin) can delete the volumes later with
**Delete volumes**; otherwise they are removed automatically after the number of days your admins set. Tick *Also
delete volumes* to remove everything at once — the data is lost.

Whether data on disk is really erased depends on the storage: some storage classes keep the disk after the volume
is deleted, and data on a node folder or a static NFS share stays where it is.
