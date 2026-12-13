import { Badge, Button, FileButton, Stack, Text } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { byId, DataTable, type Column } from "../components/DataTable";
import { api } from "../api";
import { useMe } from "../App";
import { EmptyState, PageTitle, QueryState } from "../components/common";
import { showError } from "../notify";

interface HelmChart {
  id: string; repo: string; name: string; version: string; digest: string; size: number;
  source: "fetched" | "uploaded"; createdBy: string; createdAt: string; usedBy: string[];
}

// Stored Helm charts: downloaded once on first use and reused for every
// preview/deploy/upgrade, or uploaded by hand (used in templates with repo
// "uploaded"). Admins can delete them.
export function HelmChartsPage() {
  const me = useMe();
  const isAdmin = !!me.data?.isAdmin;
  const canUpload = isAdmin || !!me.data?.canCreateTemplates;
  const charts = useQuery({ queryKey: ["helm-charts"], queryFn: () => api.get<HelmChart[]>("/helm-charts") });
  const queryClient = useQueryClient();
  const [busy, setBusy] = useState(false);
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["helm-charts"] });

  async function upload(file: File | null) {
    if (!file) return;
    setBusy(true);
    try {
      const body = new FormData();
      body.append("chart", file);
      const data = await api.upload<{ name: string; version: string }>("/helm-charts", body);
      notifications.show({ color: "green", message: `Uploaded ${data.name} ${data.version}: use repo "uploaded", chart "${data.name}", version "${data.version}"`, autoClose: 10000 });
      refresh();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  async function remove(c: HelmChart) {
    const note = c.source === "fetched" ? "It is downloaded again the next time a template needs it." : "Templates using it will stop working.";
    if (!confirm(`Delete ${c.name} ${c.version}? ${note}`)) return;
    try {
      await api.delete(`/helm-charts/${c.id}`);
      refresh();
    } catch (e) {
      showError(e);
    }
  }

  return (
    <>
      <PageTitle title="Helm charts" description="Charts used by Helm templates: downloaded once and reused, or uploaded by hand." actions={canUpload && (
        <FileButton onChange={upload} accept=".tgz,application/gzip,application/x-gzip">
          {(props) => <Button {...props} loading={busy}>Upload chart (.tgz)</Button>}
        </FileButton>
      )} />
      <Stack>
        <Text size="sm" c="dimmed" maw={900}>
          Charts are downloaded once, on first use, and stored in KubeBound's database; previews, deploys and upgrades reuse the
          stored copy, so the chart cannot change under the same version. Uploaded charts are used in a template with repo
          <code> uploaded</code> and the chart's name and version. Admins can delete stored charts; a deleted downloaded chart is
          fetched again when it is next needed.
        </Text>
        <QueryState isLoading={charts.isLoading} error={charts.error}>
          {charts.data?.length === 0 ? (
            <EmptyState icon="⎈" title="No charts stored yet">
              Charts appear here after a Helm template is first previewed or deployed, or when you upload one.
            </EmptyState>
          ) : (
            <DataTable id="helm-charts" columns={chartColumns(isAdmin, remove)} rows={charts.data ?? []} rowKey={byId} highlight={false} miw={760} />
          )}
        </QueryState>
      </Stack>
    </>
  );
}

// Columns of the stored Helm chart list; admins can delete.
function chartColumns(isAdmin: boolean, remove: (c: HelmChart) => void): Column<HelmChart>[] {
  const columns: Column<HelmChart>[] = [
    { key: "chart", name: "Chart", sort: (c) => `${c.name} ${c.version}`, render: (c) => <Text fw={600} size="sm">{c.name} <Text span c="dimmed" size="sm">{c.version}</Text></Text> },
    { key: "repo", name: "Repo", sort: (c) => c.repo, render: (c) => <Text ff="monospace" size="sm" style={{ wordBreak: "break-all" }}>{c.repo}</Text> },
    { key: "source", name: "Source", sort: (c) => c.source, render: (c) => <Badge color={c.source === "uploaded" ? "blue" : "gray"}>{c.source}</Badge> },
    { key: "size", name: "Size", sort: (c) => c.size, render: (c) => `${Math.max(1, Math.round(c.size / 1024))} KB` },
    { key: "stored", name: "Stored", sort: (c) => c.createdAt, render: (c) => <>{new Date(c.createdAt).toLocaleDateString()}<Text size="xs" c="dimmed">{c.createdBy}</Text></> },
    { key: "usedBy", name: "Used by", sort: (c) => c.usedBy.length, render: (c) => c.usedBy.length ? c.usedBy.join(", ") : <Text span c="dimmed" size="sm">—</Text> },
  ];
  if (isAdmin) columns.push({ key: "actions", name: "", render: (c) => <Button size="compact-xs" variant="subtle" color="red" onClick={() => remove(c)}>Delete</Button> });
  return columns;
}
