# Examples

KubeBound ships with working examples: templates with their catalog items, ready to read or copy. They are inside the
app, so they work without internet access — only the container images and charts they use come from outside.

## The examples

| Example | Shows |
|---|---|
| Web application | Deployment, Service, optional Ingress and ConfigMap; a toggle with `if`, a number field, a `for` loop, optional env vars |
| Generic container | any image (free text with a pattern), a number field, a textarea with `nindent` for env vars, optional public URL |
| PostgreSQL | a StatefulSet with `volumeClaimTemplates`, a random password, a connection string output |
| PostgreSQL (Helm) | the Helm engine: the chart unchanged, only a values file rendered |
| Redis | a random password in a Secret, `if` blocks for an optional volume, a connection output |
| Jupyter Notebook | a random namespace, an optional line (`var.gpu?`) for GPUs, `if` / `else`, inline random, `quote` |
| VS Code (code-server) | a generated password, a public URL, sizes as dropdowns |
| Scheduled job | a CronJob with the schedule as a dropdown, a command as text; suspended by **Disable** |
| S3 object storage | generated access keys, two service ports, a public URL for the console |
| podinfo (Helm demo) | the smallest Helm template |

## Using them

- *Build → Examples* (admins) shows each example's template and catalog items side by side, with the YAML.
- **Use this** creates a real, published template and its catalog items (unpublished, so you can check them first) under a name you choose; catalog items are
  named `<name>-<item>`. Change them freely: the examples themselves never change.
- Template creators find the same list under *Templates → From an example*.

Read an example next to [Placeholder language](placeholders.md) — each one starts with a comment saying what it
shows.

## In an air-gapped install

The examples pull public images (and charts for the Helm ones). Before cloning, mirror the image into your registry
and change the image in the template, or point the Helm repository at your mirror — see
[Air-gapped install](../operate/air-gapped.md).
