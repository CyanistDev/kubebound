import { Alert, Badge, Button, Group, List, Modal, MultiSelect, Stack, Text, TextInput } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { DataTable, type Column } from "./DataTable";
import { api } from "../api";
import { QueryState, PICK_LIMIT } from "./common";
import { showError } from "../notify";
import type { User } from "../types";
import { DESCRIPTION_MAX, NAME_MAX, limitProps } from "../limits";

interface GroupRow { name: string; source: string; description?: string; members: number; memberIds?: string[] }

/** The part after "local:", URL-encoded, as the group routes take it. */
const groupPath = (name: string) => "/admin/groups/" + encodeURIComponent(name.replace(/^local:/, ""));

// Users & roles → Groups: local groups (create, members, delete with a warning that lists what goes with it) and
// the LDAP/OIDC groups users brought at login (read-only).
export function GroupsTab({ users, onChanged }: { users: User[]; onChanged: () => void }) {
  const groups = useQuery({ queryKey: ["admin-groups"], queryFn: () => api.get<{ groups: GroupRow[] }>("/admin/groups") });
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [editing, setEditing] = useState<GroupRow | null>(null);
  const [members, setMembers] = useState<string[]>([]);
  const [deleting, setDeleting] = useState<{ group: GroupRow; usage: string[] } | null>(null);
  const changed = async () => {
    await queryClient.invalidateQueries({ queryKey: ["admin-groups"] });
    onChanged();
  };
  const userOptions = users.map((u) => ({ value: u.id, label: `${u.source}:${u.username}${u.displayName && u.displayName !== u.username ? ` (${u.displayName})` : ""}` }));

  async function create() {
    try {
      const out = await api.post<{ name: string }>("/admin/groups", { name, description });
      notifications.show({ color: "green", message: `Group ${out.name} created` });
      setName("");
      setDescription("");
      await changed();
    } catch (e) {
      showError(e);
    }
  }
  async function saveMembers() {
    if (!editing) return;
    try {
      await api.put(groupPath(editing.name) + "/members", { userIds: members });
      notifications.show({ color: "green", message: `Members of ${editing.name} saved` });
      setEditing(null);
      await changed();
    } catch (e) {
      showError(e);
    }
  }
  async function askDelete(group: GroupRow) {
    try {
      const out = await api.get<{ usage: string[] }>(groupPath(group.name) + "/usage");
      setDeleting({ group, usage: out.usage });
    } catch (e) {
      showError(e);
    }
  }
  async function confirmDelete() {
    if (!deleting) return;
    try {
      await api.delete(groupPath(deleting.group.name));
      notifications.show({ color: "green", message: `Group ${deleting.group.name} deleted` });
      setDeleting(null);
      await changed();
    } catch (e) {
      showError(e);
    }
  }

  return (
    <Stack maw={900}>
      <Text size="sm" c="dimmed">
        Local groups are made here and named <code>local:&lt;name&gt;</code>; use them like any group for roles, sharing, quotas,
        lifecycle rules and approvers. Groups from Keycloak/LDAP come with each login and are shown read-only.
      </Text>
      <Group align="flex-end" wrap="wrap">
        <TextInput {...limitProps(name, NAME_MAX)} label="New group" placeholder="Platform Team" w={220} value={name} onChange={(e) => setName(e.currentTarget.value)} />
        <TextInput {...limitProps(description, DESCRIPTION_MAX)} label="Description" placeholder="optional" w={300} value={description} onChange={(e) => setDescription(e.currentTarget.value)} />
        <Button onClick={create} disabled={!name.trim()}>Create group</Button>
      </Group>
      <QueryState isLoading={groups.isLoading} error={groups.error}>
        {groups.data?.groups.length === 0 ? <Text size="sm" c="dimmed">No groups yet.</Text> : (
          <DataTable id="groups" columns={groupColumns((g) => { setEditing(g); setMembers(g.memberIds ?? []); }, (g) => void askDelete(g))}
            rows={groups.data?.groups ?? []} rowKey={groupKey} highlight={false} />
        )}
      </QueryState>

      <Modal opened={!!editing} onClose={() => setEditing(null)} title={`Members of ${editing?.name ?? ""}`}>
        <Stack>
          <MultiSelect limit={PICK_LIMIT} label="Users" placeholder="Search users" searchable data={userOptions} value={members} onChange={setMembers} nothingFoundMessage="No such user"
            comboboxProps={{ withinPortal: false }} />
          <Group justify="flex-end">
            <Button variant="default" onClick={() => setEditing(null)}>Cancel</Button>
            <Button onClick={saveMembers}>Save members</Button>
          </Group>
        </Stack>
      </Modal>

      <Modal opened={!!deleting} onClose={() => setDeleting(null)} title={`Delete ${deleting?.group.name ?? ""}?`}>
        <Stack>
          {deleting && deleting.usage.length > 0 ? (
            <Alert color="red" title="This also removes">
              <List size="sm">{deleting.usage.map((u) => <List.Item key={u}>{u}</List.Item>)}</List>
              <Text size="sm" mt="xs">Members lose whatever they had only through this group.</Text>
            </Alert>
          ) : (
            <Text size="sm">The group is not used anywhere; only its {deleting?.group.members ?? 0} membership(s) go.</Text>
          )}
          <Group justify="flex-end">
            <Button variant="default" onClick={() => setDeleting(null)}>Cancel</Button>
            <Button color="red" onClick={confirmDelete}>Delete group</Button>
          </Group>
        </Stack>
      </Modal>
    </Stack>
  );
}

const groupKey = (g: GroupRow) => g.name;

// Columns of the group list; only local groups can be changed here (the others come from LDAP/OIDC at login).
function groupColumns(editMembers: (g: GroupRow) => void, remove: (g: GroupRow) => void): Column<GroupRow>[] {
  return [
    { key: "group", name: "Group", sort: (g) => g.name, render: (g) => <><b>{g.name}</b>{g.description && <Text size="xs" c="dimmed">{g.description}</Text>}</> },
    { key: "source", name: "Source", sort: (g) => g.source, render: (g) => <Badge variant="light" color={g.source === "local" ? "blue" : "gray"}>{g.source === "local" ? "local" : g.source.toUpperCase()}</Badge> },
    { key: "members", name: "Members", sort: (g) => g.members, render: (g) => g.members },
    { key: "actions", name: "", render: (g) => g.source === "local" ? (
      <Group gap="xs" wrap="nowrap" justify="flex-end">
        <Button size="compact-sm" variant="light" onClick={() => editMembers(g)}>Members</Button>
        <Button size="compact-sm" variant="subtle" color="red" onClick={() => remove(g)}>Delete</Button>
      </Group>
    ) : <Text size="xs" c="dimmed" ta="right">synced at login</Text> },
  ];
}
