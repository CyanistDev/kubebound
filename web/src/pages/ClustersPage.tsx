import { Alert, Badge, Button, FileButton, Group, Modal, PasswordInput, Select, Stack, Tabs, Text, TextInput, Textarea } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { DataTable, type Column } from "../components/DataTable";
import { api, errorText } from "../api";
import { PageTitle, QueryState } from "../components/common";
import { formatDate } from "../format";
import { showError } from "../notify";
import { withHelp } from "../components/Help";
import { CLUSTER_NAME_MAX, NAME_MAX, limitProps } from "../limits";

interface ClusterView { name: string; displayName: string; apiUrl: string; auth: string; builtin: boolean; apps: number }
interface ClusterInfo { version: string; canCreateNamespaces: boolean; canCreateDeployments: boolean; canReadPodLogs: boolean }
interface TestResult { ok: boolean; error?: string; info?: ClusterInfo; contexts?: string[] }

// Admin page: clusters KubeBound can deploy to. "local" is the cluster
// KubeBound runs in; others are added here with a token or client certificate.
export function ClustersPage() {
  const clusters = useQuery({ queryKey: ["clusters"], queryFn: () => api.get<ClusterView[]>("/admin/clusters") });
  const [addOpen, add] = useDisclosure();
  const queryClient = useQueryClient();

  async function remove(name: string) {
    if (!window.confirm(`Remove cluster ${name}? Apps must be deleted first.`)) return;
    try {
      await api.delete(`/admin/clusters/${name}`);
      await queryClient.invalidateQueries({ queryKey: ["clusters"] });
      notifications.show({ color: "green", message: `Cluster ${name} removed` });
    } catch (e) {
      showError(e);
    }
  }

  return (
    <>
      <PageTitle title="Clusters" description="Kubernetes clusters KubeBound deploys to; catalog items choose which ones they may use." actions={<Button onClick={add.open}>Add cluster</Button>} />
      <QueryState isLoading={clusters.isLoading} error={clusters.error}>
        <DataTable id="clusters" columns={clusterColumns(remove)} rows={clusters.data ?? []} rowKey={clusterKey} highlight={false} />
        {clusters.data?.length === 0 && <Text c="dimmed" mt="sm">No clusters yet.</Text>}
      </QueryState>
      <Modal opened={addOpen} onClose={add.close} title="Add cluster" size="lg">
        {addOpen && <AddClusterForm onSaved={() => { add.close(); queryClient.invalidateQueries({ queryKey: ["clusters"] }); }} />}
      </Modal>
    </>
  );
}

/** Connection test of one cluster: runs when the page opens; "Test again" repeats it. */
// One connection test per cluster, shared by the Connection and action cells (same query key).
function useClusterTest(name: string) {
  return useQuery({
    queryKey: ["cluster-test", name],
    queryFn: async () => ({ result: await api.post<TestResult>("/admin/clusters/test", { name }), at: new Date().toISOString() }),
    staleTime: 60000, retry: false,
  });
}

function ConnectionCell({ name }: { name: string }) {
  const test = useClusterTest(name);
  return test.isFetching && !test.data ? <Text size="sm" c="dimmed">testing…</Text>
    : test.error ? <Text size="sm" c="red">{errorText(test.error)}</Text>
    : <><TestBadge result={test.data?.result} />{test.data && <Text size="xs" c="dimmed">checked {formatDate(test.data.at)}</Text>}</>;
}

function ConnectionActions({ name, removable, onRemove }: { name: string; removable: boolean; onRemove: () => void }) {
  const test = useClusterTest(name);
  return (
    <Group gap={4} wrap="nowrap">
      <Button size="compact-xs" variant="light" loading={test.isFetching} onClick={() => test.refetch()} aria-label={`Test ${name} again`}>Test again</Button>
      {removable && <Button size="compact-xs" variant="subtle" color="red" onClick={onRemove} aria-label={`Remove ${name}`}>Remove</Button>}
    </Group>
  );
}

function TestBadge({ result }: { result?: TestResult }) {
  if (!result) return <Text size="sm" c="dimmed">not tested</Text>;
  if (!result.ok) return <Text size="sm" c="red">{result.error}</Text>;
  const i = result.info!;
  const missing = [!i.canCreateNamespaces && "create namespaces", !i.canCreateDeployments && "create deployments", !i.canReadPodLogs && "read logs"].filter(Boolean);
  return (
    <Group gap={4}>
      <Badge color={missing.length ? "orange" : "green"}>{i.version}</Badge>
      {missing.length > 0 && <Text size="xs" c="orange">cannot: {missing.join(", ")}</Text>}
    </Group>
  );
}

function AddClusterForm({ onSaved }: { onSaved: () => void }) {
  const [mode, setMode] = useState<string | null>("kubeconfig");
  const [name, setName] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [kubeconfig, setKubeconfig] = useState("");
  const [context, setContext] = useState<string | null>(null);
  const [contexts, setContexts] = useState<string[]>([]);
  const [fields, setFields] = useState({ apiUrl: "", caBundle: "", token: "", clientCert: "", clientKey: "" });
  const [authKind, setAuthKind] = useState<string | null>("token");
  const [result, setResult] = useState<TestResult | null>(null);
  const [busy, setBusy] = useState(false);

  function payload() {
    if (mode === "kubeconfig") return { name, displayName, kubeconfig, context: context ?? "" };
    const creds = authKind === "token"
      ? { apiUrl: fields.apiUrl, caBundle: fields.caBundle, token: fields.token }
      : { apiUrl: fields.apiUrl, caBundle: fields.caBundle, clientCert: fields.clientCert, clientKey: fields.clientKey };
    return { name, displayName, credentials: creds };
  }

  async function test() {
    setBusy(true);
    try {
      const r = await api.post<TestResult>("/admin/clusters/test", payload());
      setResult(r);
      if (r.contexts?.length) setContexts(r.contexts);
    } catch (e) {
      setResult({ ok: false, error: errorText(e) });
    } finally {
      setBusy(false);
    }
  }

  async function save() {
    setBusy(true);
    try {
      await api.post("/admin/clusters", payload());
      notifications.show({ color: "green", message: `Cluster ${name} added` });
      onSaved();
    } catch (e) {
      setResult({ ok: false, error: errorText(e) });
    } finally {
      setBusy(false);
    }
  }

  async function readFile(file: File | null) {
    if (file) setKubeconfig(await file.text());
  }

  const set = (key: keyof typeof fields) => (e: { currentTarget: { value: string } }) => setFields({ ...fields, [key]: e.currentTarget.value });

  return (
    <Stack>
      <Group grow>
        <TextInput {...limitProps(name, CLUSTER_NAME_MAX)} label={withHelp("Name", "clusterName")} description="used by catalog items, e.g. gpu-cluster" value={name} onChange={(e) => setName(e.currentTarget.value)} required />
        <TextInput {...limitProps(displayName, NAME_MAX)} label="Display name" value={displayName} onChange={(e) => setDisplayName(e.currentTarget.value)} />
      </Group>
      <Tabs value={mode} onChange={setMode}>
        <Tabs.List mb="sm">
          <Tabs.Tab value="kubeconfig">Import kubeconfig</Tabs.Tab>
          <Tabs.Tab value="fields">Fill in fields</Tabs.Tab>
        </Tabs.List>
        <Tabs.Panel value="kubeconfig">
          <Stack gap="xs">
            <Group>
              <FileButton onChange={readFile}>{(props) => <Button variant="default" size="xs" {...props}>Choose file…</Button>}</FileButton>
              <Text size="xs" c="dimmed">or paste below. Must contain the data itself (kubectl config view --raw --flatten); a service-account token is recommended.</Text>
            </Group>
            <Textarea autosize minRows={6} maxRows={14} value={kubeconfig} onChange={(e) => setKubeconfig(e.currentTarget.value)} styles={{ input: { fontFamily: "monospace", fontSize: 12 } }} />
            {contexts.length > 1 && <Select label="Context" data={contexts} value={context} onChange={setContext} placeholder="current context" clearable />}
          </Stack>
        </Tabs.Panel>
        <Tabs.Panel value="fields">
          <Stack gap="xs">
            <TextInput label="API server URL" placeholder="https://kubernetes.example.com:6443" value={fields.apiUrl} onChange={set("apiUrl")} />
            <Textarea label="CA certificate (PEM)" description="empty = trust the system CAs" autosize minRows={2} value={fields.caBundle} onChange={set("caBundle")} styles={{ input: { fontFamily: "monospace", fontSize: 12 } }} />
            <Select label="Login with" data={[{ value: "token", label: "Bearer token (service account)" }, { value: "cert", label: "Client certificate" }]} value={authKind} onChange={setAuthKind} allowDeselect={false} />
            {authKind === "token" ? (
              <PasswordInput label="Token" value={fields.token} onChange={set("token")} />
            ) : (
              <>
                <Textarea label="Client certificate (PEM)" autosize minRows={2} value={fields.clientCert} onChange={set("clientCert")} styles={{ input: { fontFamily: "monospace", fontSize: 12 } }} />
                <Textarea label="Client key (PEM)" autosize minRows={2} value={fields.clientKey} onChange={set("clientKey")} styles={{ input: { fontFamily: "monospace", fontSize: 12 } }} />
              </>
            )}
          </Stack>
        </Tabs.Panel>
      </Tabs>

      {result && (result.ok
        ? <Alert color="green">Connected: Kubernetes {result.info?.version}. <TestBadge result={result} /></Alert>
        : <Alert color="red">{result.error}</Alert>)}
      <Text size="xs" c="dimmed">Tokens and keys are stored encrypted. Saving tests the connection first.</Text>
      <Group justify="flex-end">
        <Button variant="default" onClick={test} loading={busy}>Test connection</Button>
        <Button onClick={save} loading={busy} disabled={!name}>Save</Button>
      </Group>
    </Stack>
  );
}

const clusterKey = (c: ClusterView) => c.name;

// Columns of the cluster list; "This cluster" (built in) cannot be removed.
function clusterColumns(remove: (name: string) => void): Column<ClusterView>[] {
  return [
    { key: "name", name: "Name", sort: (c) => c.name, render: (c) => <><Text fw={500}>{c.name}</Text><Text size="xs" c="dimmed">{c.displayName}</Text></> },
    { key: "api", name: "API server", sort: (c) => c.apiUrl, render: (c) => <Text ff="monospace" fz="sm">{c.apiUrl}</Text> },
    { key: "auth", name: "Login", sort: (c) => c.auth, render: (c) => c.auth },
    { key: "apps", name: "Apps", sort: (c) => c.apps, render: (c) => c.apps },
    { key: "connection", name: "Connection", render: (c) => <ConnectionCell name={c.name} /> },
    { key: "actions", name: "", render: (c) => <ConnectionActions name={c.name} removable={!c.builtin} onRemove={() => remove(c.name)} /> },
  ];
}
