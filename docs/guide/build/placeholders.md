# Placeholder language

Templates are plain YAML with **placeholders** between `${{` and `}}`. Everything outside them is copied unchanged,
so Helm-style `{{ }}`, shell `${VAR}` and normal text are never touched. This page is the complete reference: values,
random values, filters, optional lines, `if` blocks and `for` loops. The template editor's **Reference** tab has the
same language as short lines to copy.

## Placeholders at a glance

| You write | Result |
|---|---|
| `${{ var.ram }}` | the value of variable `ram` (configured in the catalog item's form) |
| `${{ app.namespace }}` | a built-in value (list below) |
| `${{ random.hex(16) }}` | 16 random hex characters, made once per app |
| `${{ var.name \| quote }}` | the value with a filter applied |
| `${{ var.gpu? }}` | optional: **the whole line disappears** when the value is empty or not set |
| `$${{` | a literal `${{` |
| `${{# note }}` | a comment, removed from the output |

A placeholder must start and end on the same line.

## Built-in values

| Name | Meaning |
|---|---|
| `app.id`, `app.name`, `app.namespace` | the app being deployed (`app.namespace` is the rendered namespace) |
| `user.name`, `user.email` | who deploys it |
| `cluster.name` | the target cluster |
| `cluster.openshift` | `true` on OpenShift, which sets user and group IDs itself: put fixed `runAsUser` / `fsGroup` inside `${{ if not cluster.openshift }}` |
| `catalogItem.name` | the catalog item used |
| `app.host`, `app.url` | the app's public address `<namespace>.<apps domain>` and `http(s)://…`; empty when the cluster has no apps domain |

## Random values

Quick one-off values written straight into the YAML. Each place gets its own value, made when the app is created and
kept on every change and upgrade.

| Call | Characters |
|---|---|
| `random.hex(n)` | `0-9 a-f` |
| `random.string(n)` | `a-z A-Z 0-9` |
| `random.lower(n)` | `a-z 0-9`, first character a letter (good for names) |
| `random.digits(n)` | `0-9` |
| `random.password(n)` | letters, digits and `- _ . ~ + = @ %` (safe in YAML and shell) |
| `random.base64url(n)` | `a-z A-Z 0-9 - _` |
| `random.charset(n, "name")` | an admin-defined charset |
| `random.uuid()` | a UUID |

**When the same value is needed in several places** — a token in a Secret *and* on the app page — or when you want to
change length or charset without editing YAML, use a **random variable** instead: write `${{ var.token }}`
everywhere and set its kind to *Random* in the form creator ([Random fields](form-creator.md#random-fields)).

## Filters

`${{ value | filter }}`, and they chain: `${{ var.name | lower | trunc(20) | quote }}`.

| Filter | Does |
|---|---|
| `quote`, `squote` | wrap in `"…"` / `'…'` — use for any text that could look like a number, `yes`, or contain `:` |
| `default("x")` | use `"x"` when the value is not set |
| `base64` | for Secret `data:` (or simply use `stringData:`) |
| `lower`, `upper`, `trim`, `trunc(n)` | text helpers |
| `replace("a", "b")` | replace text |
| `join(",")` | list → text |
| `indent(n)`, `nindent(n)` | indent multi-line values (`nindent` starts with a new line) |
| `toYaml`, `toJson` | write a list or object as YAML or JSON |
| `sha256` | a hash, e.g. in an annotation to restart pods when a config changes |

## Optional line — `?`

```yaml
resources:
  limits:
    memory: ${{ var.ram }}
    ${{ var.gpu? }}          # removed completely when var.gpu is empty
```

This pairs well with an option whose value is a YAML snippet: *No GPU* → (empty), *1 GPU slice, 18 GB* →
`nvidia.com/mig-1g.18gb: 1`.

## Blocks — `if`, `else if`, `else`, `end`

```yaml
${{ if var.gpu != "none" }}
nodeSelector:
  nvidia.com/gpu.present: "true"
${{ else if isset(var.zone) }}
nodeSelector:
  topology.kubernetes.io/zone: ${{ var.zone }}
${{ end }}
```

A block tag on a line of its own removes that whole line, so indentation stays right. Blocks can wrap whole
documents, including the `---` line, but must start and end in the same file.

### Conditions

| Write | Meaning |
|---|---|
| `var.public` | true when on / not empty / not 0 |
| `not var.public` | the opposite |
| `isset(var.zone)` | the variable has a value (not unset, not empty) |
| `var.gpu == "none"`, `!=` | compare |
| `var.replicas > 2`, `<`, `<=`, `>=` | compare numbers |
| `var.size in ["large", "xl"]` | one of a list |
| `"beta" in var.features` | a list contains a value |
| `a and b`, `a or b`, `( … )` | combine |

## Loops — `for`

For checkbox and multi-select fields (lists):

```yaml
ports:
  ${{ for port in var.ports }}
  - containerPort: ${{ port }}
  ${{ end }}
```

An unset list gives zero rows.

## Not set vs. empty

A variable is **not set** when its kind is *Unset*, when a shown field is left empty, or when *Show if* hides it.
Writing `${{ var.x }}` for a value that is not set is an **error**, so mistakes are caught before deploy. Use one of:

- `${{ var.x? }}` — drop the line,
- `${{ var.x | default("…") }}` — a fallback,
- `${{ if isset(var.x) }} … ${{ end }}` — a block.

## Common mistakes

| Message | Fix |
|---|---|
| unknown variable | the form creator has no setting for it yet: open the catalog item and configure it |
| value is not set | see *Not set vs. empty* above |
| block not closed | every `if` and `for` needs an `end` in the same file |
| invalid YAML after rendering | usually a missing `quote` or wrong `nindent`; the **Live check** sample render shows the result |
