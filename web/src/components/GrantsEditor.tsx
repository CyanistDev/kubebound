import { ActionIcon, Button, Group, Select, Stack, Text } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../api";
import { showError } from "../notify";
import { PICK_LIMIT } from "./common";

interface GrantRow { kind: "user" | "group"; subjectId: string; level: string }
interface Directory { users: { id: string; label: string }[]; groups: string[] }

interface Props {
  title: string;
  help: string;
  levels: { value: string; label: string }[];
  initial: GrantRow[];
  save: (grants: GrantRow[]) => Promise<unknown>;
}

// Shared editor for "who else may …" on templates, SKUs and apps. Users are
// picked by name; groups from the list of known groups or typed (e.g. a
// Keycloak group nobody has logged in with yet: "oidc:<name>").
export function GrantsEditor({ title, help, levels, initial, save }: Props) {
  const directory = useQuery({ queryKey: ["directory"], queryFn: () => api.get<Directory>("/directory") });
  const [rows, setRows] = useState<GrantRow[]>(initial);
  const [typed, setTyped] = useState<Record<number, string>>({});
  useEffect(() => setRows(initial), [initial]);

  const users = (directory.data?.users ?? []).map((u) => ({ value: u.id, label: u.label }));
  const groupsFor = (i: number) => [...new Set([...(directory.data?.groups ?? []), ...(rows[i]?.subjectId ? [rows[i].subjectId] : []), ...(typed[i] ? [typed[i]] : [])])];
  const update = (i: number, patch: Partial<GrantRow>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));

  async function onSave() {
    try {
      await save(rows.filter((r) => r.subjectId));
      notifications.show({ color: "green", message: `${title} saved` });
    } catch (e) {
      showError(e);
    }
  }

  return (
    <Stack gap="xs">
      <Text size="sm">{help}</Text>
      {rows.map((g, i) => (
        <Group key={i} gap="xs" wrap="nowrap">
          <Select w={100} data={[{ value: "user", label: "User" }, { value: "group", label: "Group" }]} value={g.kind}
            onChange={(v) => update(i, { kind: (v as GrantRow["kind"]) ?? "group", subjectId: "" })} allowDeselect={false} />
          <Select limit={PICK_LIMIT} style={{ flex: 1 }} searchable placeholder={g.kind === "group" ? "e.g. oidc:gpu-users" : "pick a user"}
            data={g.kind === "user" ? users : groupsFor(i)} value={g.subjectId || null}
            onChange={(v) => update(i, { subjectId: v ?? "" })}
            onSearchChange={(s) => g.kind === "group" && setTyped({ ...typed, [i]: s })}
            nothingFoundMessage={g.kind === "user" ? "users appear after their first login" : undefined} />
          <Select w={130} data={levels} value={g.level} onChange={(v) => update(i, { level: v ?? levels[0].value })} allowDeselect={false} />
          <ActionIcon variant="subtle" color="red" onClick={() => setRows(rows.filter((_, j) => j !== i))} aria-label="Remove">✕</ActionIcon>
        </Group>
      ))}
      <Group>
        <Button size="compact-sm" variant="light" onClick={() => setRows([...rows, { kind: "group", subjectId: "", level: levels[0].value }])}>Add</Button>
        <Button size="compact-sm" onClick={onSave}>Save</Button>
      </Group>
    </Stack>
  );
}
