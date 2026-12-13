import { ActionIcon, Badge, Button, Group, Modal, Paper, PasswordInput, Select, Stack, Table, Tabs, Text, TextInput, Title } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { api } from "../api";
import { PageTitle, QueryState, PICK_LIMIT } from "../components/common";
import type { User } from "../types";
import type { ApiKey } from "./ApiKeysPage";
import { showError } from "../notify";
import { withHelp } from "../components/Help";
import { GroupsTab } from "../components/GroupsTab";
import { matchesSearch } from "../paging";
import { byId, DataTable, type Column } from "../components/DataTable";
import { KEY_NAME_MAX, NAME_MAX, limitProps } from "../limits";

interface RoleBinding { role: string; subjectKind: "user" | "group"; subjectId: string; subjectName: string }
interface UserInfo { disabled: boolean; lastLoginAt: string | null; apps: number }
interface UsersResponse { users: (User & { isAdmin: boolean; roles: string[] })[]; groups: string[]; info: Record<string, UserInfo> }

const roleLabels: Record<string, string> = {
  "admin": "Full admin",
  "template-creator": "Template creator",
  "catalog-creator": "Catalog item creator",
  "api-user": "API user",
};

// Admin page: who has which platform role. Roles can be given to a user or
// to a group (local, LDAP or OIDC groups, e.g. "oidc:platform-team").
// Everyone without a role is a regular user (catalog + own apps).
export function UsersPage() {
  const users = useQuery({ queryKey: ["admin-users"], queryFn: () => api.get<UsersResponse>("/admin/users") });
  const roles = useQuery({ queryKey: ["admin-roles"], queryFn: () => api.get<RoleBinding[]>("/admin/roles") });
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["admin-users"] }).then(() => queryClient.invalidateQueries({ queryKey: ["admin-roles"] }));

  async function remove(b: RoleBinding) {
    try {
      await api.post("/admin/roles/remove", { role: b.role, subjectKind: b.subjectKind, subjectId: b.subjectId });
      await refresh();
    } catch (e) {
      showError(e);
    }
  }

  return (
    <>
      <PageTitle title="Users & roles" description="Who may do what, and every account KubeBound knows." />
      <Tabs defaultValue="users" keepMounted={false}>
        <Tabs.List mb="md">
          <Tabs.Tab value="users">Users</Tabs.Tab>
          <Tabs.Tab value="groups">Groups</Tabs.Tab>
          <Tabs.Tab value="roles">Role assignments</Tabs.Tab>
          <Tabs.Tab value="keys">API keys</Tabs.Tab>
        </Tabs.List>

        <Tabs.Panel value="roles">
          <Stack maw={900}>
            <Text size="sm" c="dimmed">
              Full admin: everything. Template creator: create templates, edit own/shared ones. Catalog item creator: build catalog items on
              published templates, edit own/shared items. API user: create API keys that act with the user's own rights.
              No role = regular user (catalog and own apps).
              Groups from Keycloak/LDAP are matched at each login (e.g. <code>oidc:gpu-users</code>).
            </Text>
            <AddRole users={users.data?.users ?? []} groups={users.data?.groups ?? []} onAdded={refresh} />
            <QueryState isLoading={roles.isLoading} error={roles.error}>
              <Table withTableBorder striped>
                <Table.Thead><Table.Tr><Table.Th>Role</Table.Th><Table.Th>Given to</Table.Th><Table.Th /></Table.Tr></Table.Thead>
                <Table.Tbody>
                  {roles.data?.map((b) => (
                    <Table.Tr key={b.role + b.subjectKind + b.subjectId}>
                      <Table.Td><Badge variant="light">{roleLabels[b.role] ?? b.role}</Badge></Table.Td>
                      <Table.Td>{b.subjectKind === "group" ? "group " : "user "}<b>{b.subjectName}</b></Table.Td>
                      <Table.Td w={40}><ActionIcon variant="subtle" color="red" onClick={() => remove(b)} aria-label="Remove">✕</ActionIcon></Table.Td>
                    </Table.Tr>
                  ))}
                </Table.Tbody>
              </Table>
              {roles.data?.length === 0 && <Text c="dimmed" size="sm">No roles assigned yet (the bootstrap admin is always admin).</Text>}
            </QueryState>
          </Stack>
        </Tabs.Panel>

        <Tabs.Panel value="users">
          <UsersTab data={users.data} isLoading={users.isLoading} error={users.error} onCreated={refresh} />
        </Tabs.Panel>

        <Tabs.Panel value="groups">
          <GroupsTab users={users.data?.users ?? []} onChanged={() => void refresh()} />
        </Tabs.Panel>

        <Tabs.Panel value="keys">
          <AllApiKeys />
        </Tabs.Panel>
      </Tabs>
    </>
  );
}

function AddRole({ users, groups, onAdded }: { users: User[]; groups: string[]; onAdded: () => void }) {
  const [role, setRole] = useState<string | null>("catalog-creator");
  const [kind, setKind] = useState<string | null>("group");
  const [subject, setSubject] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  // "Group by name": any OIDC/LDAP group, also one nobody has logged in with yet. Spaces are fine ("Platform Team").
  const [source, setSource] = useState<string | null>("oidc");
  const [groupName, setGroupName] = useState("");
  const byName = kind === "name";
  const subjectId = byName ? (groupName.trim() ? `${source}:${groupName.trim()}` : null) : subject;

  const userOptions = users.map((u) => ({ value: u.id, label: `${u.source}:${u.username}` }));
  // Groups: known ones plus whatever the admin types (e.g. a Keycloak group nobody has logged in with yet).
  const groupOptions = [...new Set([...groups, ...(search && kind === "group" ? [search] : [])])];

  async function add() {
    try {
      await api.post("/admin/roles", { role, subjectKind: byName ? "group" : kind, subjectId });
      setSubject(null);
      setGroupName("");
      onAdded();
    } catch (e) {
      showError(e);
    }
  }

  return (
    <Paper withBorder p="sm">
      <Group align="flex-end" wrap="wrap">
        <Select label={withHelp("Role", "roles")} w={180} data={Object.entries(roleLabels).map(([value, label]) => ({ value, label }))} value={role} onChange={setRole} allowDeselect={false} />
        <Select label={withHelp("Give to", "giveTo")} w={170} value={kind} onChange={(v) => { setKind(v); setSubject(null); }} allowDeselect={false}
          data={[{ value: "group", label: "Known group" }, { value: "name", label: "Group by name" }, { value: "user", label: "User" }]} />
        {byName ? (
          <>
            <Select label="From" w={110} data={[{ value: "oidc", label: "OIDC" }, { value: "ldap", label: "LDAP" }]} value={source} onChange={setSource} allowDeselect={false} />
            <TextInput label="Group name" w={240} placeholder="Platform Team" value={groupName} onChange={(e) => setGroupName(e.currentTarget.value)}
              description={`Exactly as the provider sends it; saved as ${source}:${groupName.trim() || "…"}`} />
          </>
        ) : <Select limit={PICK_LIMIT}
          label={kind === "group" ? "Group (e.g. oidc:platform)" : "User"}
          w={280}
          searchable
          data={kind === "group" ? groupOptions : userOptions}
          value={subject}
          onChange={setSubject}
          searchValue={search}
          onSearchChange={setSearch}
          nothingFoundMessage={kind === "user" ? "user must have logged in once (or create a local user)" : undefined}
        />}
        <Button onClick={add} disabled={!subjectId}>Assign</Button>
      </Group>
    </Paper>
  );
}

function UsersTab({ data, isLoading, error, onCreated }: { data?: UsersResponse; isLoading: boolean; error: unknown; onCreated: () => void }) {
  const [opened, { open, close }] = useDisclosure();
  const [form, setForm] = useState({ username: "", displayName: "", email: "", password: "" });
  const [search, setSearch] = useState("");
  const found = useMemo(() => (data?.users ?? []).filter((u) =>
    matchesSearch(search, [u.username, u.displayName, u.email, u.source, ...(u.groups ?? [])])), [data, search]);
  const columns = useMemo(() => (data ? userColumns(data, onCreated) : []), [data, onCreated]);

  async function create() {
    try {
      await api.post("/admin/users", form);
      notifications.show({ color: "green", message: `Local user ${form.username} created` });
      setForm({ username: "", displayName: "", email: "", password: "" });
      close();
      onCreated();
    } catch (e) {
      showError(e);
    }
  }
  const set = (key: keyof typeof form) => (e: { currentTarget: { value: string } }) => setForm({ ...form, [key]: e.currentTarget.value });

  return (
    <Stack>
      <Group justify="space-between">
        <Text size="sm" c="dimmed">Users appear here after their first login (LDAP/OIDC) or when created locally.</Text>
        <Button size="xs" onClick={open}>New local user</Button>
      </Group>
      <Group justify="space-between" wrap="wrap">
        <TextInput placeholder="Search name, e-mail or group" aria-label="Search users" w={300} value={search}
          onChange={(e) => setSearch(e.currentTarget.value)} />
        {data && <Text size="sm" c="dimmed">{found.length === data.users.length ? `${found.length} users` : `${found.length} of ${data.users.length} users`}</Text>}
      </Group>
      <QueryState isLoading={isLoading} error={error}>
        {data && <DataTable id="users" columns={columns} rows={found} rowKey={byId} miw={900} highlight={false} />}
        {data && found.length === 0 && <Text c="dimmed" size="sm">No user matches the search.</Text>}
      </QueryState>
      <Modal opened={opened} onClose={close} title="New local user">
        <Stack>
          <Title order={6}>Local login (no SSO)</Title>
          <TextInput {...limitProps(form.username, KEY_NAME_MAX)} label="Username" value={form.username} onChange={set("username")} />
          <TextInput {...limitProps(form.displayName, NAME_MAX)} label="Display name" value={form.displayName} onChange={set("displayName")} />
          <TextInput label="Email" value={form.email} onChange={set("email")} />
          <PasswordInput label="Password" description="at least 12 characters" value={form.password} onChange={set("password")} />
          <Button onClick={create} disabled={!form.username || form.password.length < 12}>Create</Button>
        </Stack>
      </Modal>
    </Stack>
  );
}

/** Disable/enable, reset a local password, merge into another account, delete. */
function UserActions({ user, info, users, onChanged }: { user: User; info?: UserInfo; users: User[]; onChanged: () => void }) {
  const [mode, setMode] = useState<"password" | "merge" | null>(null);
  const [password, setPassword] = useState("");
  const [into, setInto] = useState<string | null>(null);

  async function call(doIt: () => Promise<unknown>, done: string) {
    try {
      await doIt();
      notifications.show({ color: "green", message: done });
      setMode(null);
      onChanged();
    } catch (e) {
      showError(e);
    }
  }
  const disabled = !!info?.disabled;
  return (
    <Group gap={4} wrap="nowrap">
      <Button size="compact-xs" variant="subtle" onClick={() => call(() => api.post(`/admin/users/${user.id}/disable`, { disabled: !disabled }), disabled ? "User enabled" : "User disabled, sessions ended")}>
        {disabled ? "Enable" : "Disable"}
      </Button>
      {user.source === "local" && <Button size="compact-xs" variant="subtle" onClick={() => setMode("password")}>Password</Button>}
      <Button size="compact-xs" variant="subtle" onClick={() => setMode("merge")}>Merge</Button>
      <Button size="compact-xs" variant="subtle" color="red" disabled={(info?.apps ?? 0) > 0}
        title={(info?.apps ?? 0) > 0 ? "owns apps: transfer them or merge the user first" : undefined}
        onClick={() => confirm(`Delete ${user.source}:${user.username}? Their roles and grants are removed.`) && call(() => api.delete(`/admin/users/${user.id}`), "User deleted")}>
        Delete
      </Button>
      {/* Dialogs exist only while open: with thousands of users, a closed dialog per row is too much work. */}
      {mode === "password" && <Modal opened onClose={() => setMode(null)} title={`New password for ${user.username}`}>
        <Stack>
          <PasswordInput label="Password" description="at least 12 characters; the user's sessions end" value={password} onChange={(e) => setPassword(e.currentTarget.value)} />
          <Button disabled={password.length < 12} onClick={() => call(() => api.post(`/admin/users/${user.id}/password`, { password }), "Password changed")}>Set password</Button>
        </Stack>
      </Modal>}
      {mode === "merge" && <Modal opened onClose={() => setMode(null)} title={`Merge ${user.source}:${user.username} into…`}>
        <Stack>
          <Text size="sm">Apps, grants, roles, groups and created templates/catalog items move to the chosen account; this account is deleted.</Text>
          <Select limit={PICK_LIMIT} label="Keep this account" searchable value={into} onChange={setInto}
            data={users.filter((u) => u.id !== user.id).map((u) => ({ value: u.id, label: `${u.source}:${u.username}` }))} />
          <Button color="red" disabled={!into} onClick={() => call(() => api.post(`/admin/users/${user.id}/merge`, { into }), "Accounts merged")}>Merge</Button>
        </Stack>
      </Modal>}
    </Group>
  );
}

/** Admin: every API key of every user (never the key itself); revoke any of them. */
function AllApiKeys() {
  const keys = useQuery({ queryKey: ["all-api-keys"], queryFn: () => api.get<ApiKey[]>("/admin/api-keys") });
  const queryClient = useQueryClient();
  async function revoke(k: ApiKey) {
    if (!confirm(`Revoke ${k.username}'s key "${k.name}"? Scripts using it stop working at once.`)) return;
    try {
      await api.delete(`/admin/api-keys/${k.id}`);
      queryClient.invalidateQueries({ queryKey: ["all-api-keys"] });
    } catch (e) {
      showError(e);
    }
  }
  return (
    <Stack maw={1000}>
      <Text size="sm" c="dimmed">Keys work only while their user is enabled and has the API user role (or is admin). Removing the role stops all of that user's keys.</Text>
      <QueryState isLoading={keys.isLoading} error={keys.error}>
        {keys.data?.length === 0 ? <Text c="dimmed" size="sm">No API keys.</Text> : (
          <DataTable id="all-api-keys" columns={keyColumns(revoke)} rows={keys.data ?? []} rowKey={byId} highlight={false} />
        )}
      </QueryState>
    </Stack>
  );
}

// Columns of the user list (data: the users with their login/app info; onChanged reloads after an action).
function userColumns(data: UsersResponse, onChanged: () => void): Column<UsersResponse["users"][number]>[] {
  return [
    { key: "user", name: "User", sort: (u) => u.username, render: (u) => <>
      <Text fw={500}>{u.username} {data.info[u.id]?.disabled && <Badge color="gray" ml={4}>disabled</Badge>}</Text>
      <Text size="xs" c="dimmed">{u.displayName} {u.email}</Text>
    </> },
    { key: "source", name: "Source", sort: (u) => u.source, render: (u) => u.source },
    { key: "groups", name: "Groups", sort: (u) => (u.groups ?? []).join(" "), render: (u) => <Group gap={4}>{(u.groups ?? []).map((g) => <Badge key={g} variant="outline" size="sm">{g}</Badge>)}</Group> },
    { key: "roles", name: "Effective roles", sort: (u) => (u.roles ?? []).map((r) => roleLabels[r] ?? r).join(" "), render: (u) => (
      <Group gap={4}>
        {(u.roles ?? []).length === 0 ? <Text size="sm" c="dimmed">regular user</Text> : u.roles.map((r) => <Badge key={r}>{roleLabels[r] ?? r}</Badge>)}
      </Group>
    ) },
    { key: "lastLogin", name: "Last login", sort: (u) => data.info[u.id]?.lastLoginAt, render: (u) => <Text size="sm">{data.info[u.id]?.lastLoginAt ? new Date(data.info[u.id].lastLoginAt!).toLocaleString() : "never"}</Text> },
    { key: "apps", name: "Apps", sort: (u) => data.info[u.id]?.apps ?? 0, render: (u) => data.info[u.id]?.apps ?? 0 },
    { key: "actions", name: "", render: (u) => <UserActions user={u} info={data.info[u.id]} users={data.users} onChanged={onChanged} /> },
  ];
}

// Columns of the admin API-key list.
function keyColumns(revoke: (key: ApiKey) => void): Column<ApiKey>[] {
  return [
    { key: "user", name: "User", sort: (k) => k.username, render: (k) => k.username },
    { key: "name", name: "Name", sort: (k) => k.name, render: (k) => <Text fw={600} size="sm">{k.name}</Text> },
    { key: "key", name: "Key", sort: (k) => k.prefix, render: (k) => <Text ff="monospace" size="sm">{k.prefix}…</Text> },
    { key: "access", name: "Access", sort: (k) => (k.readOnly ? "read-only" : "read-write"), render: (k) => <Badge color={k.readOnly ? "gray" : "blue"}>{k.readOnly ? "read-only" : "read-write"}</Badge> },
    { key: "expires", name: "Expires", sort: (k) => k.expiresAt, render: (k) => k.expiresAt ? new Date(k.expiresAt).toLocaleDateString() : "never" },
    { key: "lastUsed", name: "Last used", sort: (k) => k.lastUsedAt, render: (k) => k.lastUsedAt ? new Date(k.lastUsedAt).toLocaleString() : "never" },
    { key: "actions", name: "", render: (k) => <Button size="compact-xs" variant="subtle" color="red" onClick={() => revoke(k)}>Revoke</Button> },
  ];
}
