# Catalog and deploy

The catalog lists every catalog item you may deploy. Opening one shows its form; filling it in and pressing
**Deploy** creates an app. This page explains each part of that, including what happens behind the button.

## The catalog

![The catalog](../../images/catalog.png)

- **Who sees what:** a catalog item appears only for users and groups its authors gave *deploy* access to. Admins
  see everything. If you miss an item, ask whoever looks after it.
- **Order:** the items deployed most come first.
- **Search and categories:** the search box matches names and descriptions; the category list narrows to one group
  (for example *Databases* or *Data science*).
- **Badges:** *Needs approval* and a lifetime such as *7 days* are shown on the card, so there are no surprises
  after deploying.

## The deploy page

![The deploy page](../../images/deploy-form.png)

The left side is the form; the right side, **What you get**, describes the result before anything is created.

### The form

Every catalog item has its own questions. Common kinds of fields:

| Field | What you do |
|---|---|
| Text, long text | type a value; the help text says what is allowed |
| Number | a whole number between the shown limits |
| Switch | on or off |
| Dropdown, radio buttons | pick one option; the option names are written for people (for example *Medium — 2 CPU, 4 GB*) |
| Checkboxes, multi-select | pick several options |

Some fields appear only after another answer (for example *Storage size* only when *Keep data* is on). Values you
never see — fixed settings, generated passwords and names — are filled in by KubeBound.

**App name** is optional: up to 63 letters, digits, spaces, `.`, `_` and `-`. Without a name the app is called after
its namespace. **Cluster** is asked only when the item can go to more than one cluster.

### What you get

Updated as you fill in the form:

| Line | Meaning |
|---|---|
| Cluster | where the app will run |
| Lifetime | when it will be paused or deleted, and how far you may extend it |
| Approval | whether someone must approve it first, and who can |
| Quota | how much of your limits the app uses, what is left, and whether the deploy would be refused |
| Creates | the Kubernetes objects that will be created (kind and name) |

Problems are shown at the field; fix them to deploy.

## What happens when you press Deploy

1. Your answers are checked again on the server.
2. Generated values (passwords, random names) are made and stored encrypted. They are made **once** and kept for
   the whole life of the app, also when you change it later.
3. The template is filled in with your answers and passes the safety checks: only allowed object kinds, everything
   inside the app's namespace, nothing that already belongs to someone else.
4. A **dry-run** on the cluster checks the objects without creating them. If the cluster would refuse one, the
   form shows why and no app is created.
5. The objects are created in the background; the app page shows the progress.

If any step fails, nothing (or as little as possible) is left behind and the app page says what went wrong in plain
words, with the cluster's own message underneath.

## Request instead of Deploy

When the item needs approval for your answers, the button says **Request**. Pressing it creates a request, not an
app: nothing is created on the cluster yet. Your answers are stored and an approver decides. See
[Approvals](approvals.md).

## Why a deploy can be refused

| Message | What to do |
|---|---|
| over your quota | pick a smaller size, delete an app you no longer need, or ask an admin for a higher quota |
| you already have the maximum number of apps | delete an app first |
| another app already uses the namespace | the item lets you choose the namespace: pick another one |
| the cluster refused an object (dry-run) | the message names the object; usually a setting of the catalog item — tell its author |
| you may not deploy this item | your access was removed; ask the item's author |

## Next

Your app is running: [My apps](my-apps.md) explains its page.
