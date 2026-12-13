import { Alert, Badge, Button, Checkbox, FileButton, Group, NumberInput, Paper, PasswordInput, Select, Switch, SimpleGrid, Stack, Table, Tabs, Text, TextInput, Title, TypographyStylesProvider } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, errorText } from "../api";
import { useMe } from "../App";
import { PageTitle, QueryState } from "../components/common";
import { LoginSettingsCard } from "../components/LoginSettingsCard";
import { showError } from "../notify";
import { withHelp } from "../components/Help";

interface General { auditRetentionDays: number; retainedVolumeDays: number; maxAppsPerUser: number; dbMaintenanceHours: number; maxUploadMB: number }
interface SettingsResponse {
  settings: General;
  defaults: General;
  about: { version: string; baseUrl: string; database: string; schema: { version: number; latestKnown: number; needsAppVersion: string; lastAppVersion: string }; oidc: boolean; ldap: boolean; adminGroups: string[] | null; extraLabels: Record<string, string> | null; clusters: string[] };
}
interface CleanupResult { ran: boolean; auditDeleted: number; volumesPurged: string[]; errors: string[] }

// Admin → Settings: runtime settings stored in the database (all replicas
// see them), the cleanup job, and read-only facts about this installation.
export function SettingsPage() {
  const data = useQuery({ queryKey: ["settings"], queryFn: () => api.get<SettingsResponse>("/admin/settings") });
  const me = useMe();
  const [form, setForm] = useState<General | null>(null);
  const [cleanup, setCleanup] = useState<CleanupResult | null>(null);
  const [busy, setBusy] = useState(false);
  const queryClient = useQueryClient();
  useEffect(() => { if (data.data) setForm(data.data.settings); }, [data.data]);

  async function save() {
    try {
      await api.put("/admin/settings", form);
      await queryClient.invalidateQueries({ queryKey: ["settings"] });
      notifications.show({ color: "green", message: "Settings saved" });
    } catch (e) {
      showError(e);
    }
  }

  async function runCleanup() {
    setBusy(true);
    try {
      setCleanup(await api.post<CleanupResult>("/admin/settings/cleanup"));
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  const set = (key: keyof General) => (v: string | number) => form && setForm({ ...form, [key]: Number(v) || 0 });
  const about = data.data?.about;

  return (
    <QueryState isLoading={data.isLoading} error={data.error}>
      {form && about && (
        <>
          <PageTitle title="Settings" description="Housekeeping, app URLs, maintenance and backups for this installation." />
          <Tabs defaultValue="general" keepMounted={false}>
            <Tabs.List mb="md">
              <Tabs.Tab value="general">General</Tabs.Tab>
              <Tabs.Tab value="maintenance">Maintenance</Tabs.Tab>
              {me.data?.backupEnabled !== false && <Tabs.Tab value="backup">Backup &amp; restore</Tabs.Tab>}
              <Tabs.Tab value="login">Login</Tabs.Tab>
              <Tabs.Tab value="assistant">AI assistant</Tabs.Tab>
              <Tabs.Tab value="about">About</Tabs.Tab>
            </Tabs.List>

            <Tabs.Panel value="general">
              <Paper withBorder p="md" maw={720}>
                <Title order={2} size="h5" mb="sm">Housekeeping</Title>
                <Stack>
                  <NumberInput hideControls label="Keep audit log entries for (days)" description="older entries are deleted by the cleanup job (7–3650)"
                    min={7} max={3650} value={form.auditRetentionDays} onChange={set("auditRetentionDays")} />
                  <NumberInput hideControls label={withHelp("Keep volumes of deleted apps for (days)", "keepVolumes")}
                    description='when an app is deleted with "keep volumes", its PVCs and namespace are removed after this time; 0 = keep forever'
                    min={0} max={3650} value={form.retainedVolumeDays} onChange={set("retainedVolumeDays")} />
                  <NumberInput hideControls label={withHelp("Max apps per user", "maxApps")} description="apps a non-admin user may have at once (retained ones not counted); 0 = unlimited"
                    min={0} max={10000} value={form.maxAppsPerUser} onChange={set("maxAppsPerUser")} />
                  <NumberInput hideControls label="Optimize the database every (hours)" description="compacts the database and refreshes its statistics for fast answers; 0 = never (leftover rows are still removed every 5 minutes)"
                    min={0} max={720} value={form.dbMaintenanceHours} onChange={set("dbMaintenanceHours")} />
                  <NumberInput hideControls label="Largest upload in Storage (MiB)" description="one file uploaded with the storage explorer; 1024 = 1 GiB; 0 = no limit (the volume's size still limits it)"
                    min={0} max={1048576} value={form.maxUploadMB} onChange={set("maxUploadMB")} />
                  <Group>
                    <Button onClick={save}>Save</Button>
                    <Button variant="default" onClick={() => setForm(data.data!.defaults)}>Reset to defaults</Button>
                  </Group>
                </Stack>
              </Paper>
              <AppURLsCard clusters={about.clusters} />
            </Tabs.Panel>

            <Tabs.Panel value="maintenance">
              <Paper withBorder p="md">
                <Title order={2} size="h5" mb="sm">Cleanup job</Title>
                <Text size="sm" mb="sm">Runs every 5 minutes on one replica: deletes old audit entries, expired retained volumes and leftover rows; applies lifecycle policies. What it changes is in the audit log as <b>system</b> (routine removal of expired sessions and old failed logins is not logged).</Text>
                <Button variant="light" onClick={runCleanup} loading={busy}>Run cleanup now</Button>
                {cleanup && (
                  <Alert mt="sm" color={cleanup.errors.length ? "orange" : "green"}>
                    {!cleanup.ran ? "Another replica is running the cleanup right now." : (
                      <>Audit entries deleted: {cleanup.auditDeleted}. Retained volumes removed: {cleanup.volumesPurged.length ? cleanup.volumesPurged.join(", ") : "none"}.
                        {cleanup.errors.length > 0 && <> Errors: {cleanup.errors.join("; ")}</>}</>
                    )}
                  </Alert>
                )}
              </Paper>
              <MaintenanceCard hours={data.data!.settings.dbMaintenanceHours} />
            </Tabs.Panel>

            {me.data?.backupEnabled !== false && <Tabs.Panel value="backup"><BackupCard /></Tabs.Panel>}

            <Tabs.Panel value="login"><LoginSettingsCard /></Tabs.Panel>

            <Tabs.Panel value="assistant"><AssistantCard /></Tabs.Panel>

            <Tabs.Panel value="about">
              <Paper withBorder p="md" maw={720}>
                <Table>
                  <Table.Tbody>
                    <Table.Tr><Table.Td>Version</Table.Td><Table.Td ff="monospace">{about.version}</Table.Td></Table.Tr>
                    <Table.Tr><Table.Td>Database</Table.Td><Table.Td>{about.database === "bundled" ? "bundled (SQLite, one replica)" : "PostgreSQL"}</Table.Td></Table.Tr>
                    <Table.Tr>
                      <Table.Td>Database version</Table.Td>
                      <Table.Td>{about.schema.version}{about.schema.needsAppVersion && <Text span c="dimmed" size="sm"> · needs KubeBound {about.schema.needsAppVersion} or newer</Text>}</Table.Td>
                    </Table.Tr>
                    <Table.Tr><Table.Td>Base URL</Table.Td><Table.Td ff="monospace">{about.baseUrl}</Table.Td></Table.Tr>
                    <Table.Tr><Table.Td>Login methods</Table.Td><Table.Td>local{about.oidc ? ", OIDC" : ""}{about.ldap ? ", LDAP" : ""} <Text span c="dimmed" size="sm">(Login tab)</Text></Table.Td></Table.Tr>
                    <Table.Tr><Table.Td>Admin groups (env)</Table.Td><Table.Td>{(about.adminGroups ?? []).join(", ") || "—"}</Table.Td></Table.Tr>
                    <Table.Tr><Table.Td>Extra labels</Table.Td><Table.Td><Group gap={4}>{Object.entries(about.extraLabels ?? {}).map(([k, v]) => <Badge key={k} variant="outline">{k}={v}</Badge>)}</Group></Table.Td></Table.Tr>
                    <Table.Tr><Table.Td>Clusters</Table.Td><Table.Td>{about.clusters.join(", ") || "—"}</Table.Td></Table.Tr>
                  </Table.Tbody>
                </Table>
              </Paper>
              <ReleaseNotes />
            </Tabs.Panel>
          </Tabs>
        </>
      )}
    </QueryState>
  );
}

interface AppURL { domain: string; ingressClass: string; tls: string; issuer?: string }

/** Per cluster: the domain apps get a URL under (<namespace>.<domain>), ingress class and TLS. */
function AppURLsCard({ clusters }: { clusters: string[] }) {
  const data = useQuery({ queryKey: ["app-urls"], queryFn: () => api.get<Record<string, AppURL>>("/admin/app-urls") });
  const [form, setForm] = useState<Record<string, AppURL>>({});
  useEffect(() => { if (data.data) setForm(data.data); }, [data.data]);
  const get = (c: string): AppURL => form[c] ?? { domain: "", ingressClass: "", tls: "none" };
  const set = (c: string, patch: Partial<AppURL>) => setForm({ ...form, [c]: { ...get(c), ...patch } });

  async function save() {
    try {
      await api.put("/admin/app-urls", form);
      notifications.show({ color: "green", message: "App URL settings saved" });
    } catch (e) {
      showError(e);
    }
  }

  return (
    <Paper withBorder p="md" mt="md">
      <Title order={2} size="h5" mb={4}>App URLs</Title>
      <Text size="sm" c="dimmed" mb="sm">
        Apps get <code>&lt;namespace&gt;.&lt;domain&gt;</code>. Needs a wildcard DNS record <code>*.&lt;domain&gt;</code> pointing at the
        cluster's ingress controller. Templates can use <code>{"${{ app.host }}"}</code> and <code>{"${{ app.url }}"}</code>; catalog items with a
        "Public URL" get an Ingress automatically.
      </Text>
      <Stack>
        {clusters.map((c) => (
          <Group key={c} align="flex-end" wrap="wrap">
            <Text fw={600} w={110}>{c}</Text>
            <TextInput label={withHelp("Domain", "ingress")} placeholder="apps.example.com (empty = off)" w={240} value={get(c).domain} onChange={(e) => set(c, { domain: e.currentTarget.value })} />
            <TextInput label="Ingress class" placeholder="e.g. nginx" w={140} value={get(c).ingressClass} onChange={(e) => set(c, { ingressClass: e.currentTarget.value })} />
            <Select label="TLS" w={230} allowDeselect={false} value={get(c).tls || "none"} onChange={(v) => set(c, { tls: v ?? "none" })}
              data={[{ value: "none", label: "None (http)" }, { value: "default", label: "Controller's default certificate" }, { value: "issuer", label: "cert-manager ClusterIssuer" }]} />
            {get(c).tls === "issuer" && <TextInput label="Issuer" w={180} value={get(c).issuer ?? ""} onChange={(e) => set(c, { issuer: e.currentTarget.value })} />}
          </Group>
        ))}
        <Group><Button onClick={save}>Save app URLs</Button></Group>
      </Stack>
    </Paper>
  );
}

/** Full backup download and restore (full admins; off with BACKUP_ENABLED=false). */
function BackupCard() {
  const me = useMe().data;
  const [charts, setCharts] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [confirmText, setConfirmText] = useState("");
  const [busy, setBusy] = useState(false);
  if (!me?.backupEnabled) return null;

  async function restore() {
    if (!file) return;
    setBusy(true);
    try {
      const data = await api.upload<{ restored: { users: number; apps: number } }>("/admin/backup/restore", file,
        { "Content-Type": "application/json", "X-KubeBound-Confirm": confirmText });
      notifications.show({ color: "green", autoClose: false, message: `Restored (users: ${data.restored.users}, apps: ${data.restored.apps}). Everyone is logged out; please log in again.` });
      setTimeout(() => window.location.assign("/login"), 2500);
    } catch (e) {
      showError(e, 20000);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Paper withBorder p="md" mt="md">
      <Title order={2} size="h5" mb={4}>Backup and restore</Title>
      <Text size="sm" c="dimmed" mb="sm" maw={900}>
        One JSON file with everything: users, roles, API keys, templates, catalog items, settings, policies, clusters and apps with
        their generated values. It works for both database types. Passwords and keys are stored only as hashes; cluster
        credentials and app secrets stay encrypted, so a restore needs the <b>same ENCRYPTION_KEYS</b>. Keep the file
        safe — it holds personal data and password hashes.
      </Text>
      <SimpleGrid cols={{ base: 1, md: 2 }}>
        <Stack gap="xs">
          <Text fw={600} size="sm">Download</Text>
          <Checkbox label="Include stored Helm charts" checked={charts} onChange={(e) => setCharts(e.currentTarget.checked)} />
          {charts
            ? <Alert color="orange" p="xs">Chart archives can make the file much larger.</Alert>
            : <Text size="xs" c="dimmed">Without charts: downloaded charts are fetched again when needed; uploaded charts are not in the file.</Text>}
          <Group><Button component="a" href={`/api/v1/admin/backup?helmCharts=${charts}`}>Download backup</Button></Group>
        </Stack>
        <Stack gap="xs" p="sm" style={{ border: "1px solid var(--mantine-color-red-filled)", borderRadius: 8 }}>
          <Text fw={600} size="sm" c="red">Restore</Text>
          <Alert color="red" p="xs">Replaces <b>all</b> current data with the file and logs everyone out. Apps are not touched in the clusters.</Alert>
          <FileButton onChange={setFile} accept="application/json,.json">
            {(props) => <Button variant="default" {...props}>{file ? file.name : "Choose backup file"}</Button>}
          </FileButton>
          <TextInput label='Type RESTORE to confirm' value={confirmText} onChange={(e) => setConfirmText(e.currentTarget.value)} maw={240} />
          <Group><Button color="red" disabled={!file || confirmText !== "RESTORE"} loading={busy} onClick={restore}>Restore</Button></Group>
        </Stack>
      </SimpleGrid>
    </Paper>
  );
}

interface Maintenance {
  database: string; sizeBytes: number;
  last: { lastRun: string; durationMs: number; sizeBefore: number; sizeAfter: number; removed: Record<string, number>; error?: string } | null;
}

const size = (b: number) => (b > 1 << 20 ? `${(b / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(b / 1024))} KB`);

/** Database size, last optimize result and "Optimize now". */
function MaintenanceCard({ hours }: { hours: number }) {
  const data = useQuery({ queryKey: ["maintenance"], queryFn: () => api.get<Maintenance>("/admin/maintenance") });
  const queryClient = useQueryClient();
  const [busy, setBusy] = useState(false);
  async function run() {
    setBusy(true);
    try {
      await api.post("/admin/maintenance/run");
      await queryClient.invalidateQueries({ queryKey: ["maintenance"] });
      notifications.show({ color: "green", message: "Database optimized" });
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }
  const m = data.data;
  const removed = Object.entries(m?.last?.removed ?? {});
  return (
    <Paper withBorder p="md" mt="md">
      <Title order={2} size="h5" mb={4}>Database maintenance</Title>
      <Text size="sm" c="dimmed" mb="sm" maw={900}>
        Every 5 minutes the cleanup job removes rows no page shows any more (expired sessions, old failed logins, grants
        and roles of deleted users or objects). {hours > 0 ? <>Every <b>{hours} hours</b></> : <>When you press the button</>} the
        database is also optimized: {m?.database === "bundled" ? "the SQLite file is compacted (VACUUM) and its statistics refreshed" : "PostgreSQL VACUUM ANALYZE on KubeBound's tables"}.
      </Text>
      <QueryState isLoading={data.isLoading} error={data.error}>
        {m && (
          <Group align="flex-start" gap="xl">
            <Table w="auto">
              <Table.Tbody>
                <Table.Tr><Table.Td>Database</Table.Td><Table.Td>{m.database === "bundled" ? "bundled (SQLite)" : "PostgreSQL"}</Table.Td></Table.Tr>
                <Table.Tr><Table.Td>Size now</Table.Td><Table.Td>{size(m.sizeBytes)}</Table.Td></Table.Tr>
                <Table.Tr><Table.Td>Last optimize</Table.Td><Table.Td>{m.last ? `${new Date(m.last.lastRun).toLocaleString()} (${m.last.durationMs} ms, ${size(m.last.sizeBefore)} → ${size(m.last.sizeAfter)})` : "never"}</Table.Td></Table.Tr>
                {m.last && <Table.Tr><Table.Td>Removed then</Table.Td><Table.Td>{removed.length ? removed.map(([k, n]) => `${k}: ${n}`).join(", ") : "nothing"}</Table.Td></Table.Tr>}
              </Table.Tbody>
            </Table>
            <Stack gap="xs">
              <Button variant="light" loading={busy} onClick={run}>Optimize now</Button>
              {m.last?.error && <Alert color="red" p="xs">{m.last.error}</Alert>}
            </Stack>
          </Group>
        )}
      </QueryState>
    </Paper>
  );
}

// "What's new": the CHANGELOG section of the running version (GET /version).
function ReleaseNotes() {
  const version = useQuery({ queryKey: ["version"], queryFn: () => api.get<{ version: string; notes: string }>("/version") });
  if (!version.data?.notes) return null;
  return (
    <Paper withBorder p="md" maw={720} mt="md">
      <Title order={3} size="h4" mb="xs">What's new in {version.data.version}</Title>
      <TypographyStylesProvider>
        <Markdown remarkPlugins={[remarkGfm]}>{version.data.notes.replace(/^## .*\n/, "")}</Markdown>
      </TypographyStylesProvider>
    </Paper>
  );
}


interface AssistantSettings { enabled: boolean; endpoint: string; model: string; timeoutSeconds: number; hasKey: boolean }
interface AssistantTest { ok: boolean; reply?: string; error?: string; seconds: number }

// AI assistant: an OpenAI-compatible endpoint. The key is write-only:
// an empty key field keeps the stored key; "Remove key" deletes it.
function AssistantCard() {
  const data = useQuery({ queryKey: ["assistant-settings"], queryFn: () => api.get<AssistantSettings>("/admin/assistant") });
  const [form, setForm] = useState<AssistantSettings | null>(null);
  const [key, setKey] = useState("");
  const [test, setTest] = useState<AssistantTest | null>(null);
  const [busy, setBusy] = useState(false);
  const queryClient = useQueryClient();
  useEffect(() => { if (data.data) setForm(data.data); }, [data.data]);

  // The values sent to save or test; key: undefined keeps the stored key, "" removes it.
  const body = (keyValue: string | undefined) => form && { enabled: form.enabled, endpoint: form.endpoint, model: form.model, timeoutSeconds: form.timeoutSeconds, key: keyValue };

  async function save(keyValue: string | undefined) {
    try {
      await api.put("/admin/assistant", body(keyValue));
      setKey("");
      await queryClient.invalidateQueries({ queryKey: ["assistant-settings"] });
      await queryClient.invalidateQueries({ queryKey: ["me"] });
      notifications.show({ color: "green", message: "AI assistant settings saved" });
    } catch (e) {
      showError(e);
    }
  }

  async function runTest() {
    setBusy(true);
    setTest(null);
    try {
      setTest(await api.post<AssistantTest>("/admin/assistant/test", body(key || undefined)));
    } catch (e) {
      setTest({ ok: false, error: errorText(e), seconds: 0 });
    } finally {
      setBusy(false);
    }
  }

  return (
    <QueryState isLoading={data.isLoading} error={data.error}>
      {form && (
        <Paper withBorder p="md" maw={720}>
          <Stack>
            <Text size="sm" c="dimmed">
              A chat for every signed-in user (the AI Assistant button above the menu). It looks things up with the user&apos;s own rights and
              prepares changes as cards the user confirms; it never changes anything by itself. The model must speak the OpenAI
              chat-completions API with tool calling (vLLM, llama.cpp, Ollama, LiteLLM, OpenAI, …). Chats are not stored on the server.
            </Text>
            <Switch label="Switched on" checked={form.enabled} onChange={(e) => setForm({ ...form, enabled: e.currentTarget.checked })} />
            <TextInput label="Endpoint" description="Base URL ending in /v1. Not this machine (loopback) or a link-local address; for a private CA see EXTRA_CA_DIR."
              placeholder="https://llm.example.com/v1" value={form.endpoint} onChange={(e) => setForm({ ...form, endpoint: e.currentTarget.value })} />
            <TextInput label="Model" placeholder="qwen3.5-9b" value={form.model} onChange={(e) => setForm({ ...form, model: e.currentTarget.value })} />
            <PasswordInput label="API key" description={form.hasKey ? "A key is stored. Leave empty to keep it." : "Optional. Sent as a Bearer token."}
              value={key} onChange={(e) => setKey(e.currentTarget.value)} autoComplete="off" />
            <NumberInput label="Timeout per model call (seconds)" min={5} max={600} value={form.timeoutSeconds} onChange={(v) => setForm({ ...form, timeoutSeconds: Number(v) || 0 })} />
            {test && (test.ok
              ? <Alert color="green">The model answered in {test.seconds} s: {test.reply}</Alert>
              : <Alert color="red">{test.error}</Alert>)}
            <Group>
              <Button onClick={() => void save(key || undefined)}>Save</Button>
              <Button variant="default" onClick={() => void runTest()} loading={busy}>Test</Button>
              {form.hasKey && <Button variant="subtle" color="red" onClick={() => void save("")}>Remove key</Button>}
            </Group>
          </Stack>
        </Paper>
      )}
    </QueryState>
  );
}
