# Your first app

This walk-through deploys one app from the catalog, opens it and cleans it up again. It takes about five minutes.
The exact catalog items you see depend on what your platform team has set up for you.

## 1. Open the catalog

Click **Catalog** in the menu (it is also the start page). Each card is a catalog item you may deploy. Use the
search box or pick a category to narrow the list; the items you use most come first.

![The catalog](../../images/catalog.png)

Small badges on a card tell you more before you open it:

- **Needs approval** — someone has to say yes before the app is created (see [Approvals](../apps/approvals.md)).
- **A lifetime** such as *7 days* — the app is paused or deleted after that time unless you extend it.

If the catalog is empty, nobody has given you an item yet. Ask your platform team; they decide who sees what.

## 2. Fill in the form

Click a card. The page shows the form on the left and **What you get** on the right.

![The deploy page](../../images/deploy-form.png)

1. **App name** — optional, a name to recognise the app by (letters, digits, spaces, `.`, `_` and `-`). Without one,
   the app is called after its namespace.
2. **Cluster** — only shown when the item can go to more than one cluster.
3. The item's own questions — sizes, versions, options. Fields marked * are required.

While you type, KubeBound checks your answers and updates *What you get*: the
cluster, the lifetime, whether approval is needed and by whom, how much of your quota the app will use, and (under
**Creates**) the Kubernetes objects it will create. Problems are shown at the field.

## 3. Deploy

Press **Deploy** (or **Request** when the item needs approval). KubeBound takes you to the app's page and creates
it in the background; the page follows the progress, e.g. *applying 3 of 7: Deployment/web*. Most apps are
**Running** within a minute; big images can take longer the first time.

## 4. Use the app

The app page's **Overview** tab has a *Getting started* box with what the catalog item wants you to know: the
address of the app (**Open the app**), user names, connection strings. Passwords and tokens are hidden; press
**Show hidden values** to see them (this is written to the audit log).

![An app page](../../images/app-page.png)

## 5. Clean up

When you are done, press **Delete** on the app page. Data volumes are **kept** unless you tick *Also delete
volumes* — kept volumes stay for a while (your admins decide how long) so you can still get your data back.

Next: everything the app page can do is in [My apps](../apps/my-apps.md).
