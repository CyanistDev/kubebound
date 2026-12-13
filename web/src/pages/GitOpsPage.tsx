import { Alert, Badge, Button, Code, Group, NumberInput, Paper, PasswordInput, Stack, Text, TextInput, Title } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../api";
import { PageTitle, QueryState } from "../components/common";
import { showError } from "../notify";
import { withHelp } from "../components/Help";

interface GitOpsConfig {
  url: string; branch: string; path: string; intervalMinutes: number; hasToken: boolean;
  lastSync?: string; lastCommit?: string; lastResult?: string;
}
interface SyncResult { commit: string; created: string[]; updated: string[]; unchanged: string[]; notInGit: string[]; errors: string[] }

// Templates and SKUs from a Git repository (same folder format as the examples).
export function GitOpsPage() {
  const data = useQuery({ queryKey: ["gitops"], queryFn: () => api.get<GitOpsConfig>("/admin/gitops") });
  const queryClient = useQueryClient();
  const [form, setForm] = useState({ url: "", branch: "main", path: "", intervalMinutes: 0 });
  const [token, setToken] = useState("");
  const [result, setResult] = useState<SyncResult | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (data.data) setForm({ url: data.data.url ?? "", branch: data.data.branch || "main", path: data.data.path ?? "", intervalMinutes: data.data.intervalMinutes ?? 0 });
  }, [data.data]);

  async function save(removeToken = false) {
    try {
      await api.put("/admin/gitops", { ...form, token: removeToken ? "" : token || undefined });
      setToken("");
      notifications.show({ color: "green", message: "GitOps settings saved" });
      queryClient.invalidateQueries({ queryKey: ["gitops"] });
    } catch (e) {
      showError(e);
    }
  }

  async function sync() {
    setBusy(true);
    try {
      setResult(await api.post<SyncResult>("/admin/gitops/sync"));
      queryClient.invalidateQueries({ queryKey: ["gitops"] });
    } catch (e) {
      showError(e, 15000);
    } finally {
      setBusy(false);
    }
  }

  const d = data.data;
  return (
    <>
      <PageTitle title="GitOps" description="Keep templates and catalog items in a Git repository and sync them here." actions={d?.url && <Button loading={busy} onClick={sync}>Sync now</Button>} />
      <QueryState isLoading={data.isLoading} error={data.error}>
        <Stack maw={860}>
          <Text size="sm" c="dimmed">
            Keep templates and catalog items in a Git repository and review changes as pull requests. Layout: one folder per template with
            <Code>template.yaml</Code> and <Code>item-*.yaml</Code> (same as the examples under Templates → From an example). A sync creates or updates them and
            publishes a new version only when something changed. Items removed from Git are listed, never deleted. Access (grants)
            is still set here in KubeBound.
          </Text>
          <Paper withBorder p="md">
            <Stack>
              <TextInput label="Repository URL" placeholder="https://git.example.com/platform/kubebound-catalog.git" value={form.url}
                onChange={(e) => setForm({ ...form, url: e.currentTarget.value })} description="https only; empty = GitOps off" />
              <Group grow>
                <TextInput label="Branch" value={form.branch} onChange={(e) => setForm({ ...form, branch: e.currentTarget.value })} />
                <TextInput label="Folder" placeholder="(repository root)" value={form.path} onChange={(e) => setForm({ ...form, path: e.currentTarget.value })} />
                <NumberInput hideControls label={withHelp("Sync every (minutes)", "gitopsSync")} description="0 = only with Sync now" min={0} max={10080} value={form.intervalMinutes}
                  onChange={(v) => setForm({ ...form, intervalMinutes: Number(v) || 0 })} />
              </Group>
              <PasswordInput label="Access token" description={d?.hasToken ? "a token is stored; leave empty to keep it" : "for private repositories (read-only token)"}
                value={token} onChange={(e) => setToken(e.currentTarget.value)} />
              <Group>
                <Button onClick={() => save()}>Save</Button>
                {d?.hasToken && <Button variant="subtle" color="red" onClick={() => save(true)}>Remove stored token</Button>}
              </Group>
            </Stack>
          </Paper>
          {d?.lastSync && (
            <Text size="sm">Last sync {new Date(d.lastSync).toLocaleString()} · commit <Code>{(d.lastCommit ?? "").slice(0, 10)}</Code> · {d.lastResult}</Text>
          )}
          {result && (
            <Paper withBorder p="md">
              <Title order={5} mb="xs">Sync result <Code>{result.commit.slice(0, 10)}</Code></Title>
              {[["created", "green", result.created], ["updated", "blue", result.updated], ["unchanged", "gray", result.unchanged], ["not in Git any more", "orange", result.notInGit]].map(([label, color, list]) =>
                (list as string[]).length > 0 && (
                  <Group key={label as string} gap={4} mb={4}>
                    <Text size="sm" w={150}>{label as string}</Text>
                    {(list as string[]).map((x) => <Badge key={x} color={color as string}>{x}</Badge>)}
                  </Group>
                ))}
              {result.errors.length > 0 && <Alert color="red" mt="sm">{result.errors.map((e) => <div key={e}>{e}</div>)}</Alert>}
            </Paper>
          )}
        </Stack>
      </QueryState>
    </>
  );
}
