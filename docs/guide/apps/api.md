# API keys and the API

Everything you can do in KubeBound's pages you can also do from scripts and pipelines with its REST API. The
**API** page (menu → Guides → API) has your keys and a reference of every call.

You need the **API user** role to create keys (admins always may). If you do not see the API page, ask an admin.

## Creating a key

1. Open **API → My API keys** and press **New API key**.
2. Give it a **name** (what it is for, e.g. *ci-pipeline*).
3. Optional: **Read-only (GET requests only)** — the key can look but not change anything.
4. Optional: **Expires after (days)** — up to 3650; empty = never.
5. Press **Create key** and **copy the key now**: it is shown only once. KubeBound keeps only a fingerprint of it.

A key starts with `kb_`. You can have up to 20. The list shows when each key was last used; **Delete** revokes it
at once.

## Using a key

Send it as a bearer token. All calls are under `/api/v1`:

```bash
curl -H "Authorization: Bearer kb_…" https://kubebound.example.com/api/v1/apps
```

Deploy from a script and wait until it is finished (up to 10 minutes):

```bash
curl -X POST -H "Authorization: Bearer kb_…" -H "Content-Type: application/json" \
  -d '{"name": "ci-test", "answers": {"size": "small"}}' \
  "https://kubebound.example.com/api/v1/catalog/<item id>/deploy?wait=true"
```

The key **acts as you**: it sees and may do exactly what you see and may do in the pages. It stops working when
it expires, when you delete it, when your account is disabled, or when you lose the API user role.

A key cannot manage API keys and cannot restore backups — those need a login. A read-only key cannot download
backups either.

## The API reference

**API → API reference** lists every call, with a search box: what it does, who may call it, its parameters, an
example request and answer, and a ready `curl` line. The same description is available as OpenAPI at
`/api/v1/api-docs/openapi.json` for tools that generate clients.

## Tips

- Option fields take the option's **value**, not the name shown in the form; the reference and
  `GET /api/v1/catalog/<item id>` show both.
- Errors come back as JSON with a `message` (and `fields` for form problems), with the same text the pages show.
- From a browser session (not a key), changing calls also need the header `X-KubeBound-Request: 1`; keys do not.
- Before 0.0.10, catalog items were called SKUs in the API. The old names (`/api/v1/skus…`, the role `sku-creator`)
  are not accepted any more: use `/catalog-items`, `catalogItemId` and `catalog-creator`.
