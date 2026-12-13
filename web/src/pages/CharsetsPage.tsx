import { ActionIcon, Button, Group, Paper, Stack, Text, TextInput } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../api";
import { PageTitle, QueryState } from "../components/common";
import { showError } from "../notify";

// Admin-defined character sets for random values (used by name in random
// fields and in random.charset(n, "name")).
export function CharsetsPage() {
  const charsets = useQuery({ queryKey: ["charsets"], queryFn: () => api.get<Record<string, string>>("/admin/charsets") });
  const builtin = useQuery({ queryKey: ["charsets-builtin"], queryFn: () => api.get<{ name: string; chars: string }[]>("/admin/charsets/builtin") });
  const [rows, setRows] = useState<{ name: string; chars: string }[]>([]);
  const queryClient = useQueryClient();

  useEffect(() => {
    if (charsets.data) setRows(Object.entries(charsets.data).map(([name, chars]) => ({ name, chars })));
  }, [charsets.data]);

  async function save() {
    try {
      const value = Object.fromEntries(rows.filter((r) => r.name).map((r) => [r.name, r.chars]));
      await api.put("/admin/charsets", value);
      await queryClient.invalidateQueries({ queryKey: ["charsets"] });
      notifications.show({ color: "green", message: "Charsets saved" });
    } catch (e) {
      showError(e);
    }
  }

  const update = (i: number, patch: Partial<{ name: string; chars: string }>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));

  return (
    <>
      <PageTitle title="Charsets" description="Character sets for random values such as passwords and names, usable by name in catalog item forms." />
      <Text c="dimmed" mb="md">Built-in charsets are fixed. Add your own below (printable ASCII, no spaces, quotes, \ or $).</Text>
      <QueryState isLoading={charsets.isLoading || builtin.isLoading} error={charsets.error ?? builtin.error}>
        <Paper withBorder p="md" maw={720}>
          <Stack gap="xs">
            {(builtin.data ?? []).map((b) => (
              <Group key={b.name} gap="xs" wrap="nowrap" title="Built in, cannot be changed">
                <TextInput value={b.name} disabled readOnly w={220} />
                <TextInput value={b.chars} disabled readOnly style={{ flex: 1 }} styles={{ input: { fontFamily: "monospace" } }} />
                <ActionIcon variant="subtle" color="gray" disabled aria-label="Built in">🔒</ActionIcon>
              </Group>
            ))}
            {rows.map((r, i) => (
              <Group key={i} gap="xs" wrap="nowrap">
                <TextInput placeholder="name, e.g. no-confusing" value={r.name} onChange={(e) => update(i, { name: e.currentTarget.value })} w={220} />
                <TextInput placeholder="characters" value={r.chars} onChange={(e) => update(i, { chars: e.currentTarget.value })} style={{ flex: 1 }} styles={{ input: { fontFamily: "monospace" } }} />
                <ActionIcon variant="subtle" color="red" onClick={() => setRows(rows.filter((_, j) => j !== i))} aria-label="Remove">✕</ActionIcon>
              </Group>
            ))}
            <Group>
              <Button size="compact-sm" variant="light" onClick={() => setRows([...rows, { name: "", chars: "" }])}>Add</Button>
              <Button size="compact-sm" onClick={save}>Save</Button>
            </Group>
          </Stack>
        </Paper>
      </QueryState>
    </>
  );
}
