# Catalog items and forms

A catalog item turns a template into something people can deploy: a short form with friendly names, plus fixed and
generated values for everything they should not choose. This page covers the wizard, the form creator, field kinds
and random fields. Clusters, lifetime, approval and the public URL are on [Catalog item settings](item-settings.md).

## The wizard

**Build → Catalog items → New catalog item** opens a short wizard:

1. **Template** — the template and version, and the item's name (`<template>-<item>` is a good pattern).
2. **Fields** — for every variable the template uses: *Ask* (a form field), *Fixed* (a value you set), *Random*
   (generated once per app) or *Unset*.
3. **Form** — labels and defaults for the asked fields.
4. **Catalog & access** — display name, description, icon, category, who may deploy, and *Publish to the catalog now*.

Everything can be changed later in the form creator.

## The form creator

![The form creator](../../images/form-creator.png)

The **Form** tab lists **every `var.*` the template uses**, with the live form beside it as users will see it. Each
variable must be configured before the item can be published — also after a template upgrade adds new ones (they
are listed under *Variables not configured yet*). **Render YAML** renders the template with the preview's answers,
runs the safety checks and a dry-run on the item's first cluster, and shows the result: **Accepted by cluster …**,
or **Refused by cluster …** with the cluster's reason (users would get the same error when they deploy).

## Field kinds

| Kind | User sees | Value in the template |
|---|---|---|
| **Text** | one-line input | the typed text, checked against *Pattern* (default: letters, digits, space and `. _ @ : / -`) |
| **Textarea** | multi-line input | the typed text — insert with `\| quote` or `\| nindent(n)` |
| **Number** | number input | a whole number between *min* and *max* |
| **Toggle** | on/off switch | `true` / `false` |
| **Dropdown**, **Radio** | one choice | the chosen option's **value** |
| **Checkboxes**, **Multi-select** | several choices | a list of values (use `for` or `\| join`) |
| **Fixed** | nothing | the value you set |
| **Random** | nothing | generated once per app (below) |
| **Unset** | nothing | not set — the template must handle it |

## Field settings

- **Display name**, **help text**, **placeholder**, **group** (a section of the form), **required**, **default**.
- **Options**: *display name → value*. Users see only the name; the template gets the value, which may be empty or a
  multi-line YAML snippet.
- **Pattern** and its message for text fields; **min / max** for numbers.
- **Show if**: a condition on fields *above* this one, e.g. `var.public` or `var.gpu != ""`. Hidden fields are not
  set (see [Not set vs. empty](placeholders.md#not-set-vs-empty)).
- **Show after deploy**: show the value on the app page (choices show their display name).
- **Sensitive**: hidden on the app page until revealed; every reveal is logged. Random values that end up in a
  `Secret` are hidden automatically.

![Dropdown options](../../images/form-dropdown.png)

## Options with YAML values

Options can carry a whole multi-line snippet, so one choice can set several things:

| Display name | Value (two lines) |
|---|---|
| Small — 1 CPU, 2 GB | `cpu: "1"` / `memory: 2Gi` |
| Medium — 2 CPU, 4 GB | `cpu: "2"` / `memory: 4Gi` |

```yaml
resources:
  requests: ${{ var.size | nindent(4) }}
  limits: ${{ var.size | nindent(4) }}
```

`nindent(4)` starts the snippet on a new line and indents each of its lines by four spaces.

## Random fields

| Setting | Example |
|---|---|
| Charset | `lower-alnum` (default), `alnum`, `hex`, `digits`, `password`, `base64url`, an admin charset, or your own characters |
| Length | 1–256 |
| Prefix / suffix | `notebook-` → `notebook-k3x9p` |
| Must be a free name | `namespace` (or another kind): a new value is drawn if that name already exists in the cluster |

Values are made once per app and **kept on every change and upgrade**. If you later change the settings, existing apps
keep their old value (the upgrade notes which values were kept). To get a new value, deploy a new app.

## Extra outputs

Lines for the app page built from placeholders, e.g. a connection string
`postgres://app:${{ var.password }}@db.${{ app.namespace }}:5432/app`. Mark them *Sensitive* when they contain a
secret. The public address does not need an output: it is shown as **Open the app** when the item has a public URL.

## Publishing

**Save & publish** puts the item into the catalog of everyone with *deploy* access. Problems that stop publishing are
listed at the top (*Must be fixed before publishing*). KubeBound also renders the item once as a user who keeps every
default would get it (required fields without a default get a sample value; optional ones stay empty). If that fails
— for example the namespace comes from a field that may be left empty — a yellow **Warning** says why; publishing is
still allowed. **Save as draft** keeps your changes without publishing (a published item leaves the catalog until you publish it
again);
**Unpublish** takes a published item out of the catalog (existing apps keep running). **Clone** copies the item.
