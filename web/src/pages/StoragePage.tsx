import { Anchor, Group, Stack, Text, TextInput } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api";
import { EmptyState, PageTitle, QueryState } from "../components/common";
import { DataTable } from "../components/DataTable";
import { volumeColumns, volumeKey } from "../components/volumes";
import { StorageExplorer } from "../components/StorageExplorer";
import type { Volume } from "../types";

/** Storage: the volumes of every app the user may see (admins: all), each opening the explorer. */
export function StoragePage() {
  const { appId, volume } = useParams();
  if (appId && volume) return <VolumePage appId={appId} volume={volume} />;
  return <VolumesPage />;
}

function VolumesPage() {
  const [search, setSearch] = useState("");
  const volumes = useQuery({ queryKey: ["volumes"], queryFn: () => api.get<Volume[]>("/volumes") });
  const rows = useMemo(() => {
    const q = search.trim().toLowerCase();
    return (volumes.data ?? []).filter((v) => !q || `${v.name} ${v.appName} ${v.ownerName}`.toLowerCase().includes(q));
  }, [volumes.data, search]);
  return (
    <Stack>
      <PageTitle title="Storage" description="Files on your apps' volumes: browse, download, upload." />
      <QueryState isLoading={volumes.isLoading} error={volumes.error} page="storage">
        {volumes.data?.length === 0
          ? <EmptyState title="No volumes yet">Apps with persistent volumes show them here.</EmptyState>
          : <DataTable id="volumes" columns={volumeColumns} rows={rows} rowKey={volumeKey} miw={640}
              toolbar={<TextInput placeholder="Search volume, app or owner" value={search} onChange={(e) => setSearch(e.currentTarget.value)} w={280} />} />}
      </QueryState>
    </Stack>
  );
}

function VolumePage({ appId, volume }: { appId: string; volume: string }) {
  const app = useQuery({ queryKey: ["app", appId, "name"], queryFn: () => api.get<{ name: string }>(`/apps/${appId}`) });
  return (
    <Stack>
      <PageTitle title={volume} description={
        <Group gap={6}>
          <Anchor component={Link} to="/storage" size="sm">Storage</Anchor>
          <Text size="sm" c="dimmed">·</Text>
          <Text size="sm">app <Anchor component={Link} to={`/apps/${appId}`}>{app.data?.name ?? "…"}</Anchor></Text>
        </Group>
      } />
      <StorageExplorer appId={appId} volume={volume} />
    </Stack>
  );
}
