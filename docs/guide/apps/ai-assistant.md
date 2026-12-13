# AI assistant

When an admin has switched it on, the **AI Assistant** button above the menu opens a chat panel. You can ask in
plain words — in English or your own language — and ask it to do things: it can prepare everything you may do
yourself in KubeBound.

## What it can do

| Ask | It |
|---|---|
| "What can I deploy for a Postgres database?" | looks through the catalog items you may use |
| "Deploy a small Redis called cache-test" | checks the form answers and your quota, then shows a **card** to confirm |
| "Why is my notebook not starting?" | reads the app's status, events and recent logs and explains the problem |
| "Which of my apps expire this week? Extend notebook-1 by a week." | lists them, then shows a card for the extension |
| "Pause my old test apps" | shows one card per app |
| "What is waiting for my approval?" | lists requests you can decide (approvers) and prepares approve / reject cards |
| "Create a template for MongoDB with a 5 GiB volume" | reads the template docs, writes the files, has KubeBound check them, then shows a card (template creators) |
| "Make a catalog item for it and publish it" | prepares the catalog item and the publish step as cards (catalog item creators) |
| "Delete the old Redis template" · "Take Redis out of the catalog" | shows a **red** card with a warning |
| "Give group oidc:students 4 CPU" · "Who has the admin role?" | quotas, policies, users and roles, settings (admins) |

## Cards: nothing happens without you

The assistant never changes anything by itself. Every change — deploy, change, pause, delete, extend, approve —
is shown as a **card** that says exactly what will happen; **Show details** shows the exact request. Only when you
press **Confirm** on the card does your browser send that change, as if you had used the page yourself. **Cancel**
drops it. Cards that delete, remove, reject or take something away are **red** and start with a warning. Deleting an
app keeps its volumes unless you asked otherwise.

## It uses your rights

The assistant works through KubeBound's own API **as you**: it sees only what you can see and can only prepare what
you are allowed to do. If you ask for something your roles do not allow, it says which role you would need.
It cannot read Kubernetes secrets; passwords and tokens in what it reads are hidden before the model sees them.
Anything that involves a secret or signing in — passwords, cluster tokens, the Git token, login providers, API keys,
backups — you do on the page yourself; the assistant tells you where.

## Good to know

- It can be wrong. Read the card before confirming; for anything important, check the app page afterwards.
- Answers can take a few seconds up to a minute, depending on the model your admins run. One question at a time.
- The chat is kept only in your browser tab; it is gone when you close the tab or log out. KubeBound does not
  store it.
- The suggestions at the start of an empty chat are a good way to see what it can do.
