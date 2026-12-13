import { Button, Checkbox, Group, Modal, Select, Stack, Text } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { useMe } from "../App";
import { EmptyState, PageTitle, QueryState, PICK_LIMIT } from "../components/common";
import { Help } from "../components/Help";
import type { App, AppListItem } from "../types";
import { formatDate, formatRelative, personName } from "../format";
import { appStatus } from "../status";
import { explainProblem } from "../explain";
import { AppStateBadge, ExpiryBadge } from "../components/AppStatus";
import { QuotaBadges, type QuotaStatus } from "./QuotasPage";
import { showError } from "../notify";
import { byId, DataTable, type Column } from "../components/DataTable";


// Users see their own and shared apps. Admins see every app of every user
// ("All apps") and can delete any of them.
export function AppsPage() {
  const me = useMe();
  const isAdmin = !!me.data?.isAdmin;
  const apps = useQuery({
    queryKey: ["apps"], queryFn: () => api.get<AppListItem[]>("/apps"),
    refetchInterval: (q) => (q.state.data?.some((x) => x.state === "Deploying") ? 3000 : false),
  });
  const [owner, setOwner] = useState<string | null>("__mine");
  const [template, setTemplate] = useState<string | null>(null);
  const [sku, setSku] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<App | null>(null);

  // Filter choices come from the apps themselves.
  const all = useMemo(() => apps.data ?? [], [apps.data]);
  const options = useMemo(() => {
    const pick = (f: (a: AppListItem) => string) => [...new Set(all.map(f))].sort();
    return { owners: pick((a) => a.ownerName), templates: pick((a) => a.templateName), skus: pick((a) => a.catalogItemName) };
  }, [all]);
  const columns = useMemo(() => appColumns(isAdmin, setDeleting), [isAdmin]);
  const myId = me.data?.user.id;
  const list = useMemo(() => all.filter((a) =>
    (!isAdmin || owner === "__all" || (owner === "__mine" ? a.ownerId === myId : a.ownerName === owner)) &&
    (!template || a.templateName === template) && (!sku || a.catalogItemName === sku)), [all, isAdmin, owner, myId, template, sku]);

  return (
    <>
      <PageTitle
        title={isAdmin ? "All apps" : "My apps"}
        description={isAdmin ? "Every user's apps; filter by owner, template or catalog item." : "Your apps and the ones shared with you."}
        actions={
          <>
            {isAdmin && (
              <Select size="xs" limit={PICK_LIMIT} w={170} allowDeselect={false} searchable value={owner} onChange={setOwner}
                data={[{ value: "__mine", label: "My apps" }, { value: "__all", label: "All users" }, ...options.owners.map((u) => ({ value: u, label: u }))]} />
            )}
            <Select size="xs" limit={PICK_LIMIT} w={170} placeholder="All templates" data={options.templates} value={template} onChange={setTemplate} clearable searchable />
            <Select size="xs" limit={PICK_LIMIT} w={170} placeholder="All items" data={options.skus} value={sku} onChange={setSku} clearable searchable />
          </>
        }
      />
      {!isAdmin && <MyQuota />}
      <QueryState isLoading={apps.isLoading} error={apps.error}>
        {list.length === 0 ? (all.length ? <EmptyState title="No apps match the filters." /> : (
          <EmptyState icon="🚀" title="No apps yet" action={<Button component={Link} to="/">Open the catalog</Button>}>
            Apps you deploy from the catalog appear here, with their status, URL and connection details.
          </EmptyState>
        )) : (
          <DataTable id="apps" columns={columns} rows={list} rowKey={byId} />
        )}
      </QueryState>
      {deleting && <DeleteAppModal app={deleting} onClose={() => setDeleting(null)} />}
    </>
  );
}

/** One short line under the status: the problem in plain words, or who approves a request. */
function StatusNote({ app }: { app: AppListItem }) {
  if (app.state === "PendingApproval") {
    return <Text size="xs" c="dimmed">Waiting for {app.approvers?.length ? app.approvers.join(", ") : "an approver"}</Text>;
  }
  const s = appStatus(app);
  if (s.key === "attention") return <Text size="xs" c="red">{explainProblem(s.reason).title}</Text>;
  if (s.key === "unknown") return <Text size="xs" c="dimmed">cluster did not answer</Text>;
  return null;
}

/** The user's usage against their quota; shown only when something is limited. */
function MyQuota() {
  const quota = useQuery({ queryKey: ["my-quota"], queryFn: () => api.get<QuotaStatus>("/me/quota") });
  const limited = quota.data?.lines.filter((l) => l.limit !== "") ?? [];
  if (quota.data?.exempt || limited.length === 0) return null;
  return (
    <Group gap="xs" mb="md">
      <Text size="sm" c="dimmed">Your quota:</Text>
      <QuotaBadges lines={limited} />
    </Group>
  );
}

/** Delete confirmation used by the apps list (the app page has its own). */
function DeleteAppModal({ app, onClose }: { app: App; onClose: () => void }) {
  const queryClient = useQueryClient();
  const retained = app.state === "Retained";
  const [deleteVolumes, setDeleteVolumes] = useState(retained);
  const [busy, setBusy] = useState(false);

  async function confirm() {
    setBusy(true);
    try {
      const result = await api.post<App>(`/apps/${app.id}/delete`, { deleteVolumes });
      notifications.show({ color: result.state === "Retained" ? "orange" : "green", message: result.state === "Retained" ? result.message : `${app.name} deleted` });
      await queryClient.invalidateQueries({ queryKey: ["apps"] });
      onClose();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal opened onClose={onClose} title={`Delete ${app.name} (owner ${app.ownerName})?`}>
      <Stack>
        <Text size="sm">All Kubernetes objects of this app in {app.cluster}/{app.namespace} are removed.</Text>
        <Checkbox checked={deleteVolumes} onChange={(e) => setDeleteVolumes(e.currentTarget.checked)} disabled={retained} label="Also delete volumes (PVCs) — the data is lost" />
        <Group justify="flex-end"><Button color="red" loading={busy} onClick={confirm}>Delete</Button></Group>
      </Stack>
    </Modal>
  );
}

// Columns of the app list; admins get a Delete button per row.
function appColumns(isAdmin: boolean, onDelete: (app: App) => void): Column<AppListItem>[] {
  const columns: Column<AppListItem>[] = [
    { key: "name", name: "Name", sort: (a) => a.name, render: (a) => <Link to={`/apps/${a.id}`}>{a.name}</Link> },
    { key: "item", name: "Item", sort: (a) => a.catalogItemDisplayName, render: (a) => a.catalogItemDisplayName },
    { key: "status", name: "Status", sort: (a) => a.health?.state ?? a.state, help: <Help id="appStatus" topic="Status" />, render: (a) => <>
      <AppStateBadge app={a} health={a.health} />
      <StatusNote app={a} />
    </> },
    { key: "expires", name: "Expires", sort: (a) => (a.pinned ? null : a.expiresAt), render: (a) => a.expiresAt && !a.pinned ? <>
      <Group gap={4} wrap="nowrap">
        <Text size="sm">{formatRelative(a.expiresAt)}</Text>
        <ExpiryBadge expiresAt={a.expiresAt} pinned={a.pinned} />
      </Group>
      {new Date(a.expiresAt).getTime() - Date.now() < 3 * 86400000 && <Text size="xs"><Link to={`/apps/${a.id}`}>Extend…</Link></Text>}
    </> : <Text size="sm" c="dimmed">{a.pinned ? "never (pinned)" : "—"}</Text> },
    { key: "owner", name: "Owner", sort: (a) => personName(a.ownerDisplayName, a.ownerName), render: (a) => <span title={a.ownerName}>{personName(a.ownerDisplayName, a.ownerName)}</span> },
    { key: "created", name: "Created", sort: (a) => a.createdAt, render: (a) => <Text size="sm" style={{ whiteSpace: "nowrap" }}>{formatDate(a.createdAt)}</Text> },
    { key: "template", name: "Template", sort: (a) => a.templateName, off: true, render: (a) => a.templateName },
  ];
  if (isAdmin) columns.push({ key: "actions", name: "", render: (a) => <Button size="compact-xs" color="red" variant="subtle" onClick={() => onDelete(a)}>Delete</Button> });
  return columns;
}
