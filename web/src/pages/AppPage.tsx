import { Alert, Badge, Button, Checkbox, Code, Group, Loader, Modal, Paper, Select, SimpleGrid, Stack, Switch, Table, Tabs, Text, TextInput, Title } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import { DynamicForm, visibleAnswers, type Answers } from "../components/DynamicForm";
import { OutputsTable, PageTitle, QueryState, PICK_LIMIT } from "../components/common";
import { Help } from "../components/Help";
import { GrantsEditor } from "../components/GrantsEditor";
import type { App, AppDetail, CatalogDetail, KubeEvent, RenderedOutput, Volume } from "../types";
import { DataTable } from "../components/DataTable";
import { volumeColumns, volumeKey } from "../components/volumes";
import { AppStateBadge, ExpiryBadge } from "../components/AppStatus";
import { appStatus, liveHealth } from "../status";
import { ProblemBanner } from "../components/ProblemBanner";
import { formatDate, personName } from "../format";
import { showError } from "../notify";

export function AppPage() {
  const { id } = useParams();
  const queryClient = useQueryClient();
  const detail = useQuery({
    queryKey: ["app", id], queryFn: () => api.get<AppDetail>(`/apps/${id}`),
    // Faster while a deploy/upgrade runs in the background.
    refetchInterval: (q) => (q.state.data?.state === "Deploying" ? 2000 : 10000),
  });
  const [revealed, setRevealed] = useState<RenderedOutput[] | null>(null);

  async function reveal() {
    try {
      setRevealed(await api.post<RenderedOutput[]>(`/apps/${id}/reveal`));
    } catch (e) {
      showError(e);
    }
  }

  const d = detail.data;
  const health = d?.health;
  const status = appStatus({ state: d?.state ?? "", health: liveHealth(health) });
  const request = d?.state === "PendingApproval" || d?.state === "Rejected";
  const hasObjects = (d?.inventory?.length ?? 0) > 0;
  const outputs = revealed ?? d?.outputs ?? [];
  const hasHidden = (d?.outputs ?? []).some((o) => o.sensitive);

  return (
    <QueryState isLoading={detail.isLoading} error={detail.error} page="App">
      {d && (
        <>
          <PageTitle title={d.name} actions={<>
            {d.url && d.state !== "Deploying" && <Button component="a" href={d.url} target="_blank" rel="noopener noreferrer">Open</Button>}
            <AppActions app={d} onChanged={() => queryClient.invalidateQueries({ queryKey: ["app", id] })} />
          </>} />
          <Group gap="xs" mb="md">
            <AppStateBadge app={d} health={liveHealth(health)} />
            <Help id="appStatus" topic="Status" />
            <ExpiryBadge expiresAt={d.lifecycle.expiresAt} pinned={d.lifecycle.pinned} withinDays={7} />
            <Text size="sm" c="dimmed">{d.catalogItemDisplayName} · template v{d.templateVersion} · {d.cluster}{d.namespace && <>/<Code>{d.namespace}</Code></>} · owner <span title={d.ownerName}>{personName(d.ownerDisplayName, d.ownerName)}</span></Text>
          </Group>
          {status.key === "attention" && <ProblemBanner reason={status.reason} />}
          {d.decidedBy && d.state !== "Rejected" && (
            <Text size="sm" c="dimmed" mb="md">Approved by {d.decidedBy}{d.decisionComment ? `: “${d.decisionComment}”` : ""}</Text>
          )}
          {d.state === "Deploying" && (
            <Alert color="blue" mb="md" icon={<Loader size="xs" />} title="Deploying in the background">
              {d.message || "starting"} — this page updates by itself.
            </Alert>
          )}
          {d.message && !["Deploying", "PendingApproval", "Rejected"].includes(d.state) && <Alert color={d.state === "Failed" ? "red" : "yellow"} mb="md">{d.message}</Alert>}
          {d.problem && <Alert color="orange" mb="md">{d.problem}</Alert>}
          {d.lifecycle.warnings.map((w) => (
            <Alert key={w.policy} color="orange" mb="md" title="Scheduled clean-up">
              Policy <b>{w.policy}</b> will {w.action === "delete" ? "delete this app with all its data" : "disable this app"} on {new Date(w.due).toLocaleString()}.
              Ask an admin to pin it if it must stay.
            </Alert>
          ))}

          {request ? <RequestPanel app={d} /> : (
          <Tabs defaultValue="overview" keepMounted={false}>
            <Tabs.List mb="md">
              <Tabs.Tab value="overview">Overview</Tabs.Tab>
              {hasObjects && <Tabs.Tab value="events">Events</Tabs.Tab>}
              {hasObjects && d.can.logs && <Tabs.Tab value="logs">Logs</Tabs.Tab>}
              {hasObjects && <Tabs.Tab value="objects">Objects</Tabs.Tab>}
              {hasObjects && <Tabs.Tab value="storage">Storage</Tabs.Tab>}
              {d.can.share && <Tabs.Tab value="sharing">Sharing</Tabs.Tab>}
            </Tabs.List>

            <Tabs.Panel value="overview">
              <Stack>
                <LifetimePanel app={d} onChanged={() => queryClient.invalidateQueries({ queryKey: ["app", id] })} />
                <Paper withBorder p="md">
                  <Group justify="space-between" mb="xs">
                    <Title order={5}>Getting started</Title>
                    {hasHidden && d.can.viewSensitive && !revealed && <Button size="compact-sm" variant="light" onClick={reveal}>Show hidden values</Button>}
                  </Group>
                  <Text size="sm" mb="sm">{statusSentence(d.state, health)}</Text>
                  {d.url && (
                    <Group mb="sm" gap="xs">
                      <Button size="sm" component="a" href={d.url} target="_blank" rel="noopener noreferrer" disabled={d.state === "Deploying"}>Open the app</Button>
                      <Text size="sm" ff="monospace">{d.url}</Text>
                    </Group>
                  )}
                  {outputs.length > 0
                    ? <OutputsTable outputs={outputs.map((o) => (revealed ? o : { ...o, value: o.sensitive ? "(hidden)" : o.value, sensitive: false }))} />
                    : <Text size="sm" c="dimmed">This item has no connection details to show.</Text>}
                </Paper>
                {health && (
                  <SimpleGrid cols={{ base: 1, md: 2 }}>
                    <Paper withBorder p="md">
                      <Title order={5} mb="xs">Workloads</Title>
                      {health.workloads.length === 0 ? <Text size="sm" c="dimmed">none</Text> : health.workloads.map((w) => (
                        <Text key={w.kind + w.name} size="sm">{w.kind}/{w.name}: <b>{w.ready}/{w.desired}</b> ready</Text>
                      ))}
                    </Paper>
                    <Paper withBorder p="md">
                      <Title order={5} mb="xs">Pods</Title>
                      {health.pods.length === 0 ? <Text size="sm" c="dimmed">none</Text> : health.pods.map((p) => (
                        <Text key={p.name} size="sm" ff="monospace">
                          {p.name} — {p.phase}{p.ready ? ", ready" : ""}{p.reason ? `, ${p.reason}` : ""}{p.restarts ? `, ${p.restarts} restarts` : ""}
                        </Text>
                      ))}
                    </Paper>
                  </SimpleGrid>
                )}
              </Stack>
            </Tabs.Panel>

            <Tabs.Panel value="events"><EventsPanel appId={d.id} /></Tabs.Panel>
            <Tabs.Panel value="storage"><VolumesPanel appId={d.id} /></Tabs.Panel>
            {d.can.logs && <Tabs.Panel value="logs"><LogsPanel app={d} /></Tabs.Panel>}
            {d.can.share && (
              <Tabs.Panel value="sharing">
                <Paper withBorder p="md" maw={720}>
                  <GrantsEditor title="Sharing"
                    help="view = status and non-secret values; operate = also logs, hidden values, change/upgrade. Only the owner and admins can delete or share."
                    levels={[{ value: "view", label: "view" }, { value: "operate", label: "operate" }]}
                    initial={(d.grants ?? []) as { kind: "user" | "group"; subjectId: string; level: string }[]}
                    save={(grants) => api.put(`/apps/${d.id}/grants`, { grants })} />
                </Paper>
              </Tabs.Panel>
            )}
            <Tabs.Panel value="objects">
              <Table withTableBorder striped>
                <Table.Tbody>
                  {d.inventory.map((it) => <Table.Tr key={it.kind + it.name}><Table.Td>{it.kind}</Table.Td><Table.Td ff="monospace">{it.name}</Table.Td><Table.Td c="dimmed">{it.apiVersion}</Table.Td></Table.Tr>)}
                </Table.Tbody>
              </Table>
            </Tabs.Panel>
          </Tabs>
          )}
        </>
      )}
    </QueryState>
  );
}

function AppActions({ app, onChanged }: { app: AppDetail; onChanged: () => void }) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [deleteOpen, del] = useDisclosure();
  const [editOpen, edit] = useDisclosure();
  const [deleteVolumes, setDeleteVolumes] = useState(false);
  const [busy, setBusy] = useState(false);

  async function doDelete() {
    setBusy(true);
    try {
      const result = await api.post<App>(`/apps/${app.id}/delete`, { deleteVolumes });
      del.close();
      await queryClient.invalidateQueries({ queryKey: ["apps"] });
      if (result.state === "Retained") {
        notifications.show({ color: "orange", message: result.message });
        onChanged();
      } else {
        notifications.show({ color: "green", message: "App deleted" });
        navigate("/apps");
      }
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  async function lifecycleCall(path: string, body: object, done: string) {
    setBusy(true);
    try {
      await api.post(`/apps/${app.id}/${path}`, body);
      notifications.show({ color: "green", message: done });
      await queryClient.invalidateQueries({ queryKey: ["apps"] });
      onChanged();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  const retained = app.state === "Retained";
  const disabled = app.state === "Disabled";
  const running = app.state === "Ready" || app.state === "Failed";
  const request = app.state === "PendingApproval" || app.state === "Rejected";
  return (
    <>
      {app.can.pin && !retained && !request && (
        <Switch label="Pinned" checked={app.pinned} disabled={busy}
          title="Pinned apps never expire and are skipped by lifecycle policies"
          onChange={(e) => lifecycleCall("pin", { pinned: e.currentTarget.checked }, e.currentTarget.checked ? "App pinned" : "App unpinned")} />
      )}
      {app.can.upgrade && running && <Button variant="default" loading={busy} onClick={() => lifecycleCall("disable", {}, "App disabled (scaled to 0)")}>Disable</Button>}
      {app.can.upgrade && disabled && <Button variant="default" loading={busy} onClick={() => lifecycleCall("enable", {}, "App enabled")}>Enable</Button>}
      {app.can.upgrade && !retained && !disabled && !request && <Button variant="default" onClick={edit.open}>Change / upgrade</Button>}
      {app.can.transfer && !request && <TransferButton app={app} onDone={onChanged} />}
      {app.can.delete && <Button color="red" variant="light" onClick={() => { setDeleteVolumes(retained); del.open(); }}>
        {retained ? "Delete volumes" : app.state === "PendingApproval" ? "Cancel request" : app.state === "Rejected" ? "Remove request" : "Delete"}
      </Button>}

      <Modal opened={deleteOpen && request} onClose={del.close} title={app.state === "PendingApproval" ? `Cancel the request for ${app.name}?` : `Remove the request for ${app.name}?`}>
        <Stack>
          <Text size="sm">Nothing was created in the cluster, so nothing else is removed.</Text>
          <Button color="red" loading={busy} onClick={doDelete}>{app.state === "PendingApproval" ? "Cancel request" : "Remove request"}</Button>
        </Stack>
      </Modal>

      <Modal opened={deleteOpen && !request} onClose={del.close} title={`Delete ${app.name}?`}>
        <Stack>
          <Text size="sm">All Kubernetes objects of this app are removed{app.createdNamespace ? ", and its namespace if nothing is kept" : ""}.</Text>
          <Checkbox checked={deleteVolumes} onChange={(e) => setDeleteVolumes(e.currentTarget.checked)} disabled={retained}
            label="Also delete volumes (PVCs) — the data is lost" />
          <Text size="xs" c="dimmed">Without this, volumes are kept and the app stays as "Retained". Whether data on disk is erased depends on the storage's reclaim policy; hostPath/static NFS data stays on the node or share.</Text>
          <Button color="red" loading={busy} onClick={doDelete}>Delete</Button>
        </Stack>
      </Modal>

      <Modal opened={editOpen} onClose={edit.close} title="Change settings / upgrade" size="lg">
        {editOpen && <UpgradeForm app={app} onDone={() => { edit.close(); onChanged(); }} />}
      </Modal>
    </>
  );
}

/** A request that waits for approval or was rejected: who decides, when it was asked, the answers. */
function RequestPanel({ app }: { app: AppDetail }) {
  const item = useQuery({ queryKey: ["catalog", app.catalogItemId], queryFn: () => api.get<CatalogDetail>(`/catalog/${app.catalogItemId}`), retry: false });
  const labels = new Map((item.data?.fields ?? []).map((f) => [f.variable, f.label]));
  const answers = Object.entries(app.answers ?? {});
  const pending = app.state === "PendingApproval";
  return (
    <Paper withBorder p="lg" maw={720}>
      <Stack gap="sm">
        {pending ? (
          <>
            <Title order={2} size="h4">Waiting for approval</Title>
            <Text size="sm">
              {app.approvers?.length ? <>Approver{app.approvers.length > 1 ? "s" : ""}: <b>{app.approvers.join(", ")}</b>. </> : null}
              Nothing is created in the cluster until someone approves it.
            </Text>
          </>
        ) : (
          <>
            <Title order={2} size="h4">Request rejected</Title>
            <Text size="sm">{app.decidedBy ? <>Rejected by <b>{app.decidedBy}</b>{app.decidedAt ? ` on ${formatDate(app.decidedAt)}` : ""}.</> : "Rejected."}</Text>
            {app.decisionComment && <Alert color="red" p="xs">“{app.decisionComment}”</Alert>}
          </>
        )}
        <Text size="sm" c="dimmed">Requested {formatDate(app.createdAt)}</Text>
        {answers.length > 0 && (
          <Table withRowBorders={false} verticalSpacing={2} fz="sm">
            <Table.Tbody>
              {answers.map(([k, v]) => (
                <Table.Tr key={k}><Table.Td c="dimmed" w="40%">{labels.get(k) ?? k}</Table.Td><Table.Td>{typeof v === "string" ? v : JSON.stringify(v)}</Table.Td></Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        )}
      </Stack>
    </Paper>
  );
}

/** Lifetime of the app: expiry date, what happens then, and Extend (up to the SKU's max). */
function LifetimePanel({ app, onChanged }: { app: AppDetail; onChanged: () => void }) {
  const life = app.lifecycle;
  const [open, setOpen] = useState(false);
  if (app.state !== "Disabled" && !life.expiresAt && !life.pinned) return null;
  const expires = life.expiresAt ? new Date(life.expiresAt) : null;
  const expired = !!expires && expires.getTime() <= Date.now();
  return (
    <Paper withBorder p="md">
      <Group justify="space-between">
        <Stack gap={2}>
          <Title order={5}>Lifetime</Title>
          {app.state === "Disabled" && (
            <Text size="sm">Disabled{app.disabledAt ? ` since ${new Date(app.disabledAt).toLocaleString()}` : ""}: workloads are scaled to 0, data and settings are kept.</Text>
          )}
          {life.pinned && <Text size="sm">Pinned by an admin: never expires.</Text>}
          {expires && !life.pinned && (
            <Text size="sm" c={expired ? "red" : undefined}>
              {expired ? "Expired" : "Expires"} {expires.toLocaleString()} ({relative(expires)}); then it is {life.onExpiry === "delete" ? "deleted with all its data" : "disabled"}.
            </Text>
          )}
        </Stack>
        {expires && !life.pinned && app.can.upgrade && <Button variant="light" onClick={() => setOpen(true)}>Extend</Button>}
      </Group>
      {open && <ExtendModal app={app} onClose={() => setOpen(false)} onDone={() => { setOpen(false); onChanged(); }} />}
    </Paper>
  );
}

function relative(d: Date) {
  const hours = Math.round((d.getTime() - Date.now()) / 3600000);
  const abs = Math.abs(hours);
  const text = abs >= 48 ? `${Math.round(abs / 24)} days` : `${abs} hours`;
  return hours >= 0 ? `in ${text}` : `${text} ago`;
}

// Value for a datetime-local input (local time, minutes).
function localInput(d: Date) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function ExtendModal({ app, onClose, onDone }: { app: AppDetail; onClose: () => void; onDone: () => void }) {
  const max = app.lifecycle.extendMax ? new Date(app.lifecycle.extendMax) : null;
  const [value, setValue] = useState(localInput(max ?? new Date(Date.now() + 86400000)));
  const [busy, setBusy] = useState(false);
  const plusDays = (n: number) => {
    const d = new Date(Date.now() + n * 86400000);
    setValue(localInput(max && d > max ? max : d));
  };

  async function save() {
    setBusy(true);
    try {
      await api.post(`/apps/${app.id}/extend`, { until: new Date(value).toISOString() });
      notifications.show({ color: "green", message: "Expiry date changed" });
      onDone();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal opened onClose={onClose} title={`Extend ${app.name}`}>
      <Stack>
        <TextInput type="datetime-local" label="New expiry date" value={value} onChange={(e) => setValue(e.currentTarget.value)}
          description={max ? `Up to ${max.toLocaleString()} (the lifetime this item allows)` : undefined} />
        <Group gap="xs">
          <Button size="compact-sm" variant="default" onClick={() => plusDays(1)}>+1 day</Button>
          <Button size="compact-sm" variant="default" onClick={() => plusDays(7)}>+7 days</Button>
          {max && <Button size="compact-sm" variant="default" onClick={() => setValue(localInput(max))}>Longest</Button>}
        </Group>
        {app.state === "Disabled" && <Text size="xs" c="dimmed">After extending, use Enable to start the app again.</Text>}
        <Button onClick={save} loading={busy}>Save</Button>
      </Stack>
    </Modal>
  );
}

/** Re-opens the SKU form with the app's current answers; saving re-applies on the SKU's current template version. */
function UpgradeForm({ app, onDone }: { app: AppDetail; onDone: () => void }) {
  const form = useQuery({ queryKey: ["catalog", app.catalogItemId], queryFn: () => api.get<CatalogDetail>(`/catalog/${app.catalogItemId}`) });
  const [answers, setAnswers] = useState<Answers>(app.answers ?? {});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  useEffect(() => setAnswers(app.answers ?? {}), [app.answers]);

  async function save() {
    if (!form.data) return;
    setBusy(true);
    try {
      const result = await api.post<App>(`/apps/${app.id}/upgrade`, { answers: visibleAnswers(form.data.fields, answers) });
      notifications.show({ color: result.state === "Failed" ? "red" : "blue", message: result.state === "Failed" ? result.message : `Upgrade started (template v${result.templateVersion})` });
      onDone();
    } catch (e) {
      if (e instanceof ApiError && e.fields) setErrors(e.fields);
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  return (
    <QueryState isLoading={form.isLoading} error={form.error}>
      {form.data && (
        <Stack>
          <DynamicForm fields={form.data.fields} values={answers} onChange={setAnswers} errors={errors} />
          <Text size="xs" c="dimmed">Generated values (passwords, keys, names) stay the same.</Text>
          <Button onClick={save} loading={busy}>Apply</Button>
        </Stack>
      )}
    </QueryState>
  );
}

// The app's volumes; each opens the storage explorer.
function VolumesPanel({ appId }: { appId: string }) {
  const volumes = useQuery({ queryKey: ["app", appId, "volumes"], queryFn: () => api.get<Volume[]>(`/apps/${appId}/volumes`) });
  return (
    <QueryState isLoading={volumes.isLoading} error={volumes.error}>
      {volumes.data?.length === 0
        ? <Text c="dimmed">This app has no persistent volumes.</Text>
        : <DataTable id="app-volumes" columns={appVolumeColumns} rows={volumes.data ?? []} rowKey={volumeKey} miw={560} />}
    </QueryState>
  );
}

function EventsPanel({ appId }: { appId: string }) {
  const events = useQuery({ queryKey: ["app", appId, "events"], queryFn: () => api.get<KubeEvent[]>(`/apps/${appId}/events`), refetchInterval: 10000 });
  return (
    <QueryState isLoading={events.isLoading} error={events.error}>
      {events.data?.length === 0 ? <Text c="dimmed">No events.</Text> : (
        <Table withTableBorder striped>
          <Table.Tbody>
            {events.data?.map((e, i) => (
              <Table.Tr key={i}>
                <Table.Td style={{ whiteSpace: "nowrap" }}>{new Date(e.time).toLocaleTimeString()}</Table.Td>
                <Table.Td><Badge color={e.type === "Warning" ? "orange" : "gray"} variant="light">{e.reason}</Badge></Table.Td>
                <Table.Td ff="monospace">{e.object}</Table.Td>
                <Table.Td>{e.message}</Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      )}
    </QueryState>
  );
}

function LogsPanel({ app }: { app: AppDetail }) {
  const pods = app.health?.pods ?? [];
  const [pod, setPod] = useState<string | null>(pods[0]?.name ?? null);
  const containers = pods.find((p) => p.name === pod)?.containers ?? [];
  const [container, setContainer] = useState<string | null>(containers[0] ?? null);
  const logs = useQuery({
    queryKey: ["app", app.id, "logs", pod, container],
    queryFn: () => api.get<{ log: string }>(`/apps/${app.id}/logs?pod=${encodeURIComponent(pod!)}&container=${encodeURIComponent(container ?? "")}`),
    enabled: !!pod,
  });
  return (
    <Stack>
      <Group>
        <Select label="Pod" data={pods.map((p) => p.name)} value={pod} onChange={(v) => { setPod(v); setContainer(pods.find((p) => p.name === v)?.containers[0] ?? null); }} w={360} />
        <Select label="Container" data={containers} value={container} onChange={setContainer} w={200} />
        <Button mt={24} variant="default" onClick={() => logs.refetch()}>Refresh</Button>
      </Group>
      <QueryState isLoading={logs.isLoading} error={logs.error}>
        <Paper withBorder p="sm" style={{ maxHeight: 520, overflow: "auto", background: "var(--kb-sunk)" }}>
          <pre style={{ margin: 0, fontSize: 12, whiteSpace: "pre-wrap" }}>{logs.data?.log || "(empty)"}</pre>
        </Paper>
      </QueryState>
    </Stack>
  );
}

/** Give the app to another user (owner or admin). */
function TransferButton({ app, onDone }: { app: AppDetail; onDone: () => void }) {
  const [open, setOpen] = useState(false);
  const [userId, setUserId] = useState<string | null>(null);
  const dir = useQuery({ queryKey: ["directory"], queryFn: () => api.get<{ users: { id: string; label: string }[] }>("/directory"), enabled: open });
  async function transfer() {
    try {
      await api.post(`/apps/${app.id}/transfer`, { userId });
      notifications.show({ color: "green", message: "Owner changed" });
      setOpen(false);
      onDone();
    } catch (e) {
      showError(e);
    }
  }
  return (
    <>
      <Button variant="default" onClick={() => setOpen(true)}>Transfer</Button>
      <Modal opened={open} onClose={() => setOpen(false)} title={`Give ${app.name} to…`}>
        <Stack>
          <Select limit={PICK_LIMIT} label="New owner" searchable value={userId} onChange={setUserId}
            data={(dir.data?.users ?? []).filter((u) => u.id !== app.ownerId).map((u) => ({ value: u.id, label: u.label }))} />
          <Text size="xs" c="dimmed">The new owner gets full control; you keep access only through sharing.</Text>
          <Button disabled={!userId} onClick={transfer}>Transfer</Button>
        </Stack>
      </Modal>
    </>
  );
}

/** One plain sentence about where the app stands (uses live workload counts). */
function statusSentence(state: string, health?: AppDetail["health"]): string {
  const f = appStatus({ state, health: liveHealth(health) });
  if (state === "Ready" && health && health.workloads.length > 0) {
    const ready = health.workloads.reduce((n, w) => n + w.ready, 0);
    const desired = health.workloads.reduce((n, w) => n + w.desired, 0);
    if (desired === 0) return "Nothing is running (scaled to zero).";
    return ready >= desired ? `${f.label}: all ${desired} part(s) ready.` : `${f.label}: ${ready} of ${desired} part(s) ready — this can take a minute after a deploy.`;
  }
  return `${f.label}: ${f.hint}.`;
}

const appVolumeColumns = volumeColumns.filter((c) => c.key !== "app" && c.key !== "owner");
