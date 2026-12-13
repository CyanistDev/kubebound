# Helm templates

A template can use an existing **Helm chart** instead of YAML files. The chart is used **unchanged**: you write only
an extra values file with the same placeholders as YAML templates, and KubeBound layers it over the chart's own
`values.yaml`. Everything else — forms, random values, quotas, safety checks, approvals — works the same.

## Creating a Helm template

1. **New template**, engine **Helm** (or *From an example → podinfo (Helm demo)* / *PostgreSQL (Helm)*).
2. On the **Settings** tab:

| Setting | Example |
|---|---|
| Chart repository | `https://charts.example.com`, `oci://registry.example.com/charts`, or `uploaded` |
| Chart | `podinfo` |
| Version | `6.7.1` — always a fixed version |
| Release name | default `app`; many charts name their objects `<release>-<chart>` |

3. Write the **values file** with placeholders:

```yaml
replicaCount: ${{ var.replicas }}
resources:
  requests:
    cpu: ${{ var.cpu | quote }}
    memory: ${{ var.memory }}
ingress:
  enabled: ${{ var.public }}
  hosts:
    - host: ${{ app.host }}
```

4. **Live check** renders the chart with sample answers and shows the resulting objects; fix problems, then
   **Save & publish**.

## What is different from YAML templates

- You cannot change the chart's own templates — customise the chart in Helm, then upload or mirror it.
- Chart **hooks** (pre-install jobs, `helm test`) and **CRDs** are not applied. Install CRDs on the cluster
  separately.
- The rendered objects pass the same safety rules: allowed kinds, one namespace, no overwriting, dry-run.
- To find the Service name for **Public URL**, look at the sample render (often `<release>-<chart>`).

## Stored charts

A chart is downloaded **once** and then kept in KubeBound's database, so deploys do not depend on the repository
being reachable. *Build → Helm charts* lists the stored charts.

![Stored Helm charts](../../images/helm-charts.png)

- The list shows which template versions use each chart.
- **Upload chart (.tgz)** (up to 20 MB) stores a chart that is not in any repository. Use `uploaded` as the
  repository and the chart's name and version from its `Chart.yaml`.
- **Delete** (admins) removes a stored copy. A downloaded chart is fetched again when next needed — which fails
  without access to its repository; templates using a deleted **uploaded** chart stop working.

Without internet access, point the repository at an internal chart mirror or upload the charts.
