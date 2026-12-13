import { Badge, Button, Checkbox, Group, Select, Text, TextInput } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { api } from "../api";
import { PageTitle, QueryState } from "../components/common";
import type { AuditEvent } from "../types";
import { textSearchFrom } from "../auditWindow";
import { byId, DataTable, type Column } from "../components/DataTable";

const PAGE = 200;
// The User list can hold thousands of names: show at most this many matches while typing.
const USER_OPTIONS = 100;

interface Filters { actor: string | null; action: string | null; result: string | null; object: string; q: string; from: string; to: string; allTime: boolean }
const empty: Filters = { actor: null, action: null, result: null, object: "", q: "", from: "", to: "", allTime: false };

// Audit log with server-side filters. Older pages load with "Load more".
export function AuditPage() {
  const facets = useQuery({ queryKey: ["audit-facets"], queryFn: () => api.get<{ actors: string[]; actions: string[] }>("/admin/audit/facets") });
  const [filters, setFilters] = useState<Filters>(empty);
  const [applied, setApplied] = useState<Filters>(empty);
  const [older, setOlder] = useState<AuditEvent[]>([]);

  const params = (f: Filters, before?: number) => {
    const p = new URLSearchParams({ limit: String(PAGE) });
    if (f.actor) p.set("actor", f.actor);
    if (f.action) p.set("action", f.action);
    if (f.result) p.set("result", f.result);
    if (f.object) p.set("object", f.object);
    if (f.q) p.set("q", f.q);
    const from = textSearchFrom(f, new Date());
    if (from) p.set("from", from);
    if (f.to) p.set("to", f.to);
    if (before) p.set("before", String(before));
    return p.toString();
  };
  const events = useQuery({ queryKey: ["audit", applied], queryFn: () => api.get<AuditEvent[]>("/admin/audit?" + params(applied)) });
  useEffect(() => setOlder([]), [applied]);

  const rows = useMemo(() => [...(events.data ?? []), ...older], [events.data, older]);
  const canLoadMore = rows.length > 0 && rows.length % PAGE === 0;
  async function loadMore() {
    const last = rows[rows.length - 1];
    setOlder([...older, ...(await api.get<AuditEvent[]>("/admin/audit?" + params(applied, last.id)))]);
  }

  // Action filter also offers prefixes like "app." for all app actions.
  const actionOptions = useMemo(() => [...new Set((facets.data?.actions ?? []).flatMap((a) => [a.split(".")[0] + ".", a]))].sort()
    .map((a) => ({ value: a, label: a.endsWith(".") ? `${a}* (all)` : a })), [facets.data]);
  const set = (patch: Partial<Filters>) => setFilters({ ...filters, ...patch });

  return (
    <>
      <PageTitle title="Audit log" description="Who did what, when and from where. Filter by user, action, result, object, text or date." />
      <Group mb="md" align="flex-end" wrap="wrap" gap="xs">
        <Select label="User" w={160} data={facets.data?.actors ?? []} limit={USER_OPTIONS} value={filters.actor} onChange={(v) => set({ actor: v })} clearable searchable />
        <Select label="Action" w={190} data={actionOptions} value={filters.action} onChange={(v) => set({ action: v })} clearable searchable />
        <Select label="Result" w={110} data={["ok", "failed"]} value={filters.result} onChange={(v) => set({ result: v })} clearable />
        <TextInput label="Object contains" w={170} value={filters.object} onChange={(e) => set({ object: e.currentTarget.value })} />
        <TextInput label="Text (object/detail)" w={170} value={filters.q} onChange={(e) => set({ q: e.currentTarget.value })} />
        <TextInput label="From" type="date" w={150} value={filters.from} onChange={(e) => set({ from: e.currentTarget.value })} />
        <TextInput label="To" type="date" w={150} value={filters.to} onChange={(e) => set({ to: e.currentTarget.value })} />
        <Checkbox label="Text search: all time (slower)" checked={filters.allTime} onChange={(e) => set({ allTime: e.currentTarget.checked })} mb={8}
          title="Without this, object and text searches look at the last 30 days unless you set From" />
        <Button onClick={() => setApplied(filters)}>Filter</Button>
        <Button variant="subtle" onClick={() => { setFilters(empty); setApplied(empty); }}>Reset</Button>
      </Group>
      {!applied.from && textSearchFrom(applied, new Date()) && (
        <Text size="xs" c="dimmed" mb="xs">Object and text searches cover the last 30 days. Tick "all time" or set From to search older entries.</Text>
      )}
      <QueryState isLoading={events.isLoading} error={events.error}>
        {rows.length === 0 ? <Text c="dimmed">No entries match.</Text> : (
          <DataTable id="audit" columns={auditColumns} rows={rows} rowKey={byId} miw={800} highlight={false} paged={false} />
        )}
        {canLoadMore && <Button mt="sm" variant="default" onClick={loadMore}>Load more</Button>}
      </QueryState>
    </>
  );
}

// Columns of the audit list.
const auditColumns: Column<AuditEvent>[] = [
  { key: "time", name: "Time", render: (e) => <span style={{ whiteSpace: "nowrap" }}>{new Date(e.at).toLocaleString()}</span> },
  { key: "who", name: "Who", render: (e) => <>{e.actor}<br /><small>{e.ip}</small></> },
  { key: "action", name: "Action", render: (e) => e.action },
  { key: "object", name: "Object", render: (e) => e.object },
  { key: "result", name: "Result", render: (e) => <Badge color={e.result === "ok" ? "green" : "red"}>{e.result}</Badge> },
  { key: "detail", name: "Detail", render: (e) => e.detail },
];
