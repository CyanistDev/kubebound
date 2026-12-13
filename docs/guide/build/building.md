# How the catalog is built

Everything users can deploy is built from two parts: a **template** (what gets created in Kubernetes) and a
**catalog item** (the form people fill in, and the rules around it). This page explains how they fit together, who
may build what, and the steps from an empty install to a first published item. The pages after it go into each part.

## Template and catalog item

| Part | What you write | Where |
|---|---|---|
| **Template** | Kubernetes YAML (or an extra values file for an unchanged Helm chart) with `${{ … }}` placeholders. Nothing about forms or labels. | Build → Templates |
| **Catalog item** | The **form**: for every variable of the template, how it gets its value (asked, fixed, random, not set), its name, options and checks. Plus clusters, lifetime, approval and who may deploy. | Build → Catalog items |

One template can carry many catalog items — "Notebook CPU" and "Notebook GPU" on the same notebook template, each
with its own form and its own audience. Templates are **versioned**: publishing makes a new version, and a catalog
item points at one version until you move it on. Both can be **cloned**.

**Built-ins.** Every install comes with three ready templates, each with one published catalog item: **Web app**,
**PostgreSQL** and **Redis** (marked *Built-in*). They are not shared with anyone until you give access, and they
cannot be changed or deleted; **Clone** one to make your own version.

**Name lengths.** Display names are at most 64 characters and descriptions at most 500; names used in Kubernetes
(templates, catalog items, apps) at most 63. While you type, the count shows under the box.

**Lists.** The Templates and Catalog items lists show when each one was **published**, newest first; never-published
ones come last. The **id** (for the API) shows when you point at a name and under the title of its page. Every list
has a **Columns** menu to show or hide columns — for example *ID*, *Version by* and *Created* — and column edges you
drag to resize. Click a column heading to sort by it (click again to reverse); the whole list is sorted, not only
the page you see. Lists show 15 rows a page; pick 25, 50 or 100 under the list. Your choices are remembered in this
browser.

![Templates](../../images/templates.png)

## Who may build

| Role | May |
|---|---|
| Template creator | create templates, edit their own and those shared with them at *edit* |
| Catalog-item creator | see all templates, create catalog items, edit their own and those shared with them at *edit* |
| Admin | everything, including the extra safety switches (privileged Pod Security, existing namespaces, cluster-scoped kinds) |

Access to a single template is set on its **Access & versions** tab (*edit*); access to a catalog item on its
**Access** tab: *deploy* (it appears in that person's catalog) or *edit* (they can change it). Grants go to users or
groups, including groups that only exist in your login provider.

## From nothing to a first item

1. **Start from an example.** *Templates → From an example* lists working templates with their catalog items (web
   app, PostgreSQL, Redis, Jupyter, code-server, a CronJob, S3 storage, Helm demos). Clone one, or create a template
   from scratch with **New template**.
2. **Write the template.** YAML files with `${{ var.… }}` where users should choose something. The **Live check** tab
   shows problems with file and line, the variables found and a sample render as you type. See
   [Writing templates](templates.md) and the [placeholder language](placeholders.md).
3. **Publish the template version** with **Save & publish**. *Save draft* keeps a working copy without changing what
   catalog items use.
4. **Create the catalog item.** *Build → Catalog items → New catalog item* opens a short wizard: pick the template,
   decide per variable *Ask / Fixed / Random / Unset*, give labels and defaults, icon, category and who may deploy.
5. **Fine-tune in the form creator**: options, help texts, checks, what is shown after deploy. The live preview shows
   the form as users will see it; **Render YAML** renders it with the preview's answers, runs the safety checks and a
   dry-run on the cluster. See [Catalog items and forms](form-creator.md).
6. **Settings**: clusters, lifetime, approval, public URL — see [Catalog item settings](item-settings.md).
7. **Save & publish.** The item appears in the catalog of everyone with *deploy* access. *Save as draft* takes a
   published item out of the catalog again until it is published.

## What users see

Users never see the template: only the catalog, the short form with your labels and help texts, *What you get*, and
then their app page with the values you chose to show.

![The deploy form](../../images/deploy-form.png)

## Checklist before publishing

- Every container has `resources` (quotas count only what is asked; see [Quotas count what you ask for](templates.md#quotas-count-what-you-ask-for)).
- Passwords and tokens are *Random* variables, kept in a `Secret`, and shown after deploy as *Sensitive*.
- Option names make sense to someone who does not know Kubernetes ("Medium — 2 CPU, 4 GB").
- A lifetime is set for anything meant to be temporary.
- **Render YAML** succeeds for the default answers and for the largest choices.
- The right people have *deploy* access, and only they.
