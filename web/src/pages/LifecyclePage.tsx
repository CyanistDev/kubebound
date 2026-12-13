import { Alert, Badge, Button, Group, Modal, NumberInput, Select, SimpleGrid, Stack, Switch, Table, Text, TextInput } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { DataTable, type Column } from "../components/DataTable";
import { Link } from "react-router-dom";
import { api } from "../api";
import { EmptyState, PageTitle, QueryState } from "../components/common";
import { showError } from "../notify";
import { withHelp } from "../components/Help";
import { NAME_MAX, limitProps } from "../limits";

interface Policy {
  id?: string;
  name: string;
  enabled: boolean;
  scope: { catalogItem?: string; template?: string; cluster?: string; owner?: string; group?: string };
  ageBasis: "created" | "updated" | "disabled";
  ageDays: number;
  action: "disable" | "delete";
  graceDays: number;
}
interface PreviewRow { appId: string; app: string; owner: string; catalogItem: string; state: string; status: "now" | "warning" | "later"; due: string }
interface CleanupResult { ran: boolean; lifecycle: string[]; volumesPurged: string[]; errors: string[] }

const basisLabel = { created: "created", updated: "last changed", disabled: "disabled" };
const statusColor = { now: "red", warning: "orange", later: "gray" };

function describe(p: Policy) {
  const scope = Object.entries(p.scope).filter(([, v]) => v).map(([k, v]) => `${k} ${v}`).join(", ") || "all apps";
  return `${p.action === "delete" ? "Delete (incl. volumes)" : "Disable"} ${scope} ${p.ageDays} days after ${basisLabel[p.ageBasis]}` +
    (p.graceDays ? `, warning ${p.graceDays} days before` : "");
}

// Admin page: rules like "apps older than 30 days → disable" or "disabled for
// 14 days → delete". The background job applies enabled policies every 5 minutes.
export function LifecyclePage() {
  const policies = useQuery({ queryKey: ["policies"], queryFn: () => api.get<Policy[]>("/admin/lifecycle/policies") });
  const queryClient = useQueryClient();
  const [editing, setEditing] = useState<Policy | null>(null);
  const [running, setRunning] = useState(false);
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["policies"] });

  async function remove(p: Policy) {
    if (!confirm(`Delete policy "${p.name}"?`)) return;
    try {
      await api.delete(`/admin/lifecycle/policies/${p.id}`);
      refresh();
    } catch (e) {
      showError(e);
    }
  }

  async function runNow() {
    setRunning(true);
    try {
      const r = await api.post<CleanupResult>("/admin/settings/cleanup");
      const done = [...r.lifecycle, ...r.volumesPurged.map((v) => `${v}: retained volumes purged`)];
      notifications.show({
        color: r.errors.length ? "red" : "green", autoClose: 15000,
        message: !r.ran ? "Another replica is running the job right now" :
          [...done, ...r.errors].join("\n") || "Nothing to do",
      });
    } catch (e) {
      showError(e);
    } finally {
      setRunning(false);
    }
  }

  return (
    <>
      <PageTitle title="Lifecycle" description="Rules that pause or clean up old apps automatically, with a warning before they act." actions={
        <>
          <Button variant="default" loading={running} onClick={runNow}>Run now</Button>
          <Button onClick={() => setEditing({ name: "", enabled: false, scope: {}, ageBasis: "created", ageDays: 30, action: "disable", graceDays: 3 })}>New policy</Button>
        </>
      } />
      <Stack>
        <Text size="sm" c="dimmed" maw={900}>
          Policies run every 5 minutes, together with item lifetimes (set per catalog item) and the clean-up of retained volumes.
          <b> Delete removes everything</b>, including volumes and the namespace KubeBound created. Apps in the grace period show a
          warning on their page. Pinned apps are never touched. Use Preview before switching a policy on.
        </Text>
        <QueryState isLoading={policies.isLoading} error={policies.error}>
          {policies.data?.length === 0 ? (
            <EmptyState icon="🧹" title="No policies yet">
              Example: "pause apps of oidc:students 30 days after creation" or "delete apps paused for 14 days". Preview shows what a policy would hit.
            </EmptyState>
          ) : (
            <DataTable id="lifecycle-policies" columns={policyColumns(setEditing, remove)} rows={policies.data ?? []} rowKey={policyKey} highlight={false} />
          )}
        </QueryState>
      </Stack>
      {editing && <PolicyModal initial={editing} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); refresh(); }} />}
    </>
  );
}

function PolicyModal({ initial, onClose, onSaved }: { initial: Policy; onClose: () => void; onSaved: () => void }) {
  const [p, setP] = useState<Policy>(initial);
  const [preview, setPreview] = useState<PreviewRow[] | null>(null);
  const [busy, setBusy] = useState(false);
  const set = (patch: Partial<Policy>) => { setP({ ...p, ...patch }); setPreview(null); };
  const setScope = (key: keyof Policy["scope"]) => (e: { currentTarget: { value: string } }) =>
    set({ scope: { ...p.scope, [key]: e.currentTarget.value.trim() || undefined } });

  async function runPreview() {
    try {
      setPreview(await api.post<PreviewRow[]>("/admin/lifecycle/preview", p));
    } catch (e) {
      showError(e);
    }
  }

  async function save() {
    setBusy(true);
    try {
      await api.put("/admin/lifecycle/policies", p);
      notifications.show({ color: "green", message: `Policy ${p.name} saved` });
      onSaved();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal opened onClose={onClose} title={initial.id ? `Edit policy ${initial.name}` : "New policy"} size="xl">
      <Stack>
        <Group align="flex-end">
          <TextInput {...limitProps(p.name, NAME_MAX)} label="Name" w={260} value={p.name} onChange={(e) => set({ name: e.currentTarget.value })} />
          <Switch label="On" checked={p.enabled} onChange={(e) => set({ enabled: e.currentTarget.checked })} mb={8} />
        </Group>
        <SimpleGrid cols={{ base: 1, sm: 4 }}>
          <Select label={withHelp("Action", "policyAction")} allowDeselect={false} value={p.action} onChange={(v) => set({ action: v as Policy["action"] })}
            data={[{ value: "disable", label: "Disable (scale to 0)" }, { value: "delete", label: "Delete with volumes" }]} />
          <NumberInput hideControls label="After (days)" min={1} max={3650} value={p.ageDays} onChange={(v) => set({ ageDays: Number(v) || 1 })} />
          <Select label={withHelp("Counted since", "countedSince")} allowDeselect={false} value={p.ageBasis} onChange={(v) => set({ ageBasis: v as Policy["ageBasis"] })}
            data={[{ value: "created", label: "created" }, { value: "updated", label: "last changed" }, { value: "disabled", label: "disabled" }]} />
          <NumberInput hideControls label={withHelp("Warn before (days)", "warnBefore")} min={0} value={p.graceDays} onChange={(v) => set({ graceDays: Number(v) || 0 })} />
        </SimpleGrid>
        <Text size="sm" fw={600}>{withHelp("Only apps matching (empty = all)", "policyScope")}</Text>
        <SimpleGrid cols={{ base: 1, sm: 3 }}>
          <TextInput label="Catalog item name" value={p.scope.catalogItem ?? ""} onChange={setScope("catalogItem")} />
          <TextInput label="Template name" value={p.scope.template ?? ""} onChange={setScope("template")} />
          <TextInput label="Cluster" value={p.scope.cluster ?? ""} onChange={setScope("cluster")} />
          <TextInput label="Owner (username)" value={p.scope.owner ?? ""} onChange={setScope("owner")} />
          <TextInput label="Owner's group" placeholder="e.g. oidc:students" value={p.scope.group ?? ""} onChange={setScope("group")} />
        </SimpleGrid>
        {p.action === "delete" && <Alert color="red">Delete removes the app's objects, its volumes (data) and the namespace KubeBound created.</Alert>}
        {preview && (
          preview.length === 0 ? <Text size="sm" c="dimmed">No app matches this policy.</Text> : (
            <Table withTableBorder>
              <Table.Thead><Table.Tr><Table.Th>App</Table.Th><Table.Th>Owner</Table.Th><Table.Th>Item</Table.Th><Table.Th>State</Table.Th><Table.Th>Acts</Table.Th></Table.Tr></Table.Thead>
              <Table.Tbody>
                {preview.map((r) => (
                  <Table.Tr key={r.appId}>
                    <Table.Td><Link to={`/apps/${r.appId}`}>{r.app}</Link></Table.Td>
                    <Table.Td>{r.owner}</Table.Td><Table.Td>{r.catalogItem}</Table.Td><Table.Td>{r.state}</Table.Td>
                    <Table.Td><Badge color={statusColor[r.status]}>{r.status === "now" ? "next run" : new Date(r.due).toLocaleDateString()}</Badge></Table.Td>
                  </Table.Tr>
                ))}
              </Table.Tbody>
            </Table>
          )
        )}
        <Group justify="flex-end">
          <Button variant="default" onClick={runPreview}>Preview</Button>
          <Button onClick={save} loading={busy}>Save</Button>
        </Group>
      </Stack>
    </Modal>
  );
}

const policyKey = (p: Policy) => p.id ?? p.name;

// Columns of the lifecycle policy list.
function policyColumns(edit: (p: Policy) => void, remove: (p: Policy) => void): Column<Policy>[] {
  return [
    { key: "name", name: "Name", sort: (p) => p.name, render: (p) => <Text fw={600} size="sm">{p.name}</Text> },
    { key: "rule", name: "Rule", sort: (p) => describe(p), render: (p) => describe(p) },
    { key: "status", name: "Status", sort: (p) => (p.enabled ? "On" : "Off"), render: (p) => <Badge color={p.enabled ? "green" : "gray"}>{p.enabled ? "On" : "Off"}</Badge> },
    { key: "actions", name: "", render: (p) => (
      <Group gap={4} wrap="nowrap">
        <Button size="compact-xs" variant="subtle" onClick={() => edit(p)}>Edit</Button>
        <Button size="compact-xs" variant="subtle" color="red" onClick={() => remove(p)}>Delete</Button>
      </Group>
    ) },
  ];
}
