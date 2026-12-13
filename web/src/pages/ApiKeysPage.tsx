import { Alert, Badge, Button, Code, CopyButton, Group, Modal, NumberInput, Stack, Switch, Tabs, Text, TextInput } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../api";
import { useMe } from "../App";
import { ApiReference } from "../components/ApiReference";
import { EmptyState, PageTitle, QueryState } from "../components/common";
import { showError } from "../notify";
import { withHelp } from "../components/Help";
import { byId, DataTable, type Column } from "../components/DataTable";
import { KEY_NAME_MAX, limitProps } from "../limits";

export interface ApiKey {
  id: string; userId: string; username: string; name: string; prefix: string; readOnly: boolean;
  expiresAt: string | null; lastUsedAt: string | null; createdAt: string;
}

const when = (t: string | null, empty = "never") => (t ? new Date(t).toLocaleString() : empty);

// My API keys + how to use the API. Only users with the "API user" role (or admins) see this page.
export function ApiKeysPage() {
  const me = useMe().data;
  return (
    <>
      <PageTitle title="API" description="Use KubeBound from scripts and pipelines with your own rights." />
      <Tabs defaultValue="keys">
        <Tabs.List mb="md">
          <Tabs.Tab value="keys">My API keys</Tabs.Tab>
          <Tabs.Tab value="reference">API reference</Tabs.Tab>
        </Tabs.List>
        <Tabs.Panel value="keys">{me?.canCreateApiKeys ? <MyKeys /> : <Text>You may not create API keys. Ask an admin for the API user role.</Text>}</Tabs.Panel>
        <Tabs.Panel value="reference"><ApiReference /></Tabs.Panel>
      </Tabs>
    </>
  );
}

function MyKeys() {
  const keys = useQuery({ queryKey: ["my-api-keys"], queryFn: () => api.get<ApiKey[]>("/me/api-keys") });
  const queryClient = useQueryClient();
  const [opened, { open, close }] = useDisclosure();
  const [form, setForm] = useState({ name: "", readOnly: false, expiresInDays: 90 });
  const [created, setCreated] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["my-api-keys"] });

  async function create() {
    setBusy(true);
    try {
      const res = await api.post<{ key: string }>("/me/api-keys", form);
      setCreated(res.key);
      close();
      setForm({ name: "", readOnly: false, expiresInDays: 90 });
      refresh();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  const columns = ownKeyColumns(remove);
  async function remove(k: ApiKey) {
    if (!confirm(`Delete the key "${k.name}"? Scripts using it stop working at once.`)) return;
    try {
      await api.delete(`/me/api-keys/${k.id}`);
      refresh();
    } catch (e) {
      showError(e);
    }
  }

  return (
    <Stack maw={1000}>
      <Text size="sm" c="dimmed">
        A key can do exactly what you can (never more). A <b>read-only</b> key can only read (GET). Keys stop working when
        they expire, when you are disabled or when your API user role is removed. Keys cannot create other keys.
      </Text>
      {created && (
        <Alert color="green" title="Copy your new key now — it is shown only once" withCloseButton onClose={() => setCreated(null)}>
          <Group gap="xs" wrap="nowrap">
            <Code style={{ wordBreak: "break-all" }}>{created}</Code>
            <CopyButton value={created}>{({ copied, copy }) => <Button size="compact-sm" onClick={copy}>{copied ? "Copied" : "Copy"}</Button>}</CopyButton>
          </Group>
          <Text size="xs" mt="xs">Use it as <Code>Authorization: Bearer {created.slice(0, 9)}…</Code></Text>
        </Alert>
      )}
      <Group><Button onClick={open}>New API key</Button></Group>
      <QueryState isLoading={keys.isLoading} error={keys.error}>
        {keys.data?.length === 0 ? (
          <EmptyState icon="🔑" title="No API keys yet">Create one for each script or pipeline, so you can delete it on its own later.</EmptyState>
        ) : (
          <DataTable id="api-keys" columns={columns} rows={keys.data ?? []} rowKey={byId} highlight={false} miw={700} />
        )}
      </QueryState>
      <Modal opened={opened} onClose={close} title="New API key">
        <Stack>
          <TextInput {...limitProps(form.name, KEY_NAME_MAX)} label="Name" description="what uses it, e.g. ci-pipeline" value={form.name} onChange={(e) => setForm({ ...form, name: e.currentTarget.value })} />
          <Switch label={withHelp("Read-only (GET requests only)", "apiKeyReadOnly")} checked={form.readOnly} onChange={(e) => setForm({ ...form, readOnly: e.currentTarget.checked })} />
          <NumberInput hideControls label="Expires after (days)" description="0 = never (not recommended)" min={0} max={3650} value={form.expiresInDays}
            onChange={(v) => setForm({ ...form, expiresInDays: Number(v) || 0 })} />
          <Button loading={busy} onClick={create}>Create key</Button>
        </Stack>
      </Modal>
    </Stack>
  );
}

// Columns of the own API-key list.
function ownKeyColumns(remove: (key: ApiKey) => void): Column<ApiKey>[] {
  return [
    { key: "name", name: "Name", sort: (k) => k.name, render: (k) => <Text fw={600} size="sm">{k.name}</Text> },
    { key: "key", name: "Key", sort: (k) => k.prefix, render: (k) => <Text ff="monospace" size="sm">{k.prefix}…</Text> },
    { key: "access", name: "Access", sort: (k) => (k.readOnly ? "read-only" : "read-write"), render: (k) => <Badge color={k.readOnly ? "gray" : "blue"}>{k.readOnly ? "read-only" : "read-write"}</Badge> },
    { key: "expires", name: "Expires", sort: (k) => k.expiresAt, render: (k) => k.expiresAt && new Date(k.expiresAt) < new Date() ? <Badge color="red">expired</Badge> : when(k.expiresAt) },
    { key: "lastUsed", name: "Last used", sort: (k) => k.lastUsedAt, render: (k) => when(k.lastUsedAt) },
    { key: "actions", name: "", render: (k) => <Button size="compact-xs" variant="subtle" color="red" onClick={() => remove(k)}>Delete</Button> },
  ];
}
