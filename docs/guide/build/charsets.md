# Charsets

A charset is a named set of characters for **random values** — passwords, tokens, names. Built-in charsets cover most
needs; admins can add their own under *Build → Charsets*, for example to match a password policy.

## Built-in charsets

| Name | Characters |
|---|---|
| `lower-alnum` | `a-z 0-9`, first character always a letter (good for Kubernetes names; the default) |
| `alnum` | `a-z A-Z 0-9` |
| `hex` | `0-9 a-f` |
| `digits` | `0-9` |
| `password` | `a-z A-Z 0-9` and `- _ . ~ + = @ %` — safe inside quoted YAML and shell |
| `base64url` | `a-z A-Z 0-9 - _` |

Built-in charsets cannot be changed or replaced.

## Your own charsets

Add a row with a **name** and the **characters**: printable ASCII, no spaces, quotes, `\` or `$`. Then use it:

- in a *Random* field in the form creator (pick it as charset), or
- in a template: `${{ random.charset(20, "no-lookalikes") }}`.

Example: `no-lookalikes` = `abcdefghjkmnpqrstuvwxyz23456789` (no `l`, `1`, `o`, `0`) for codes people type by hand.

Changing a charset affects only values generated afterwards; existing apps keep theirs. Before removing one, make
sure no catalog item or template still uses it: their next deploy would fail.
