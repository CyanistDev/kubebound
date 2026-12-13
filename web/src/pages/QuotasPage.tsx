import { Accordion, ActionIcon, Autocomplete, Badge, Button, Group, Modal, Select, Stack, Table, Tabs, Text, TextInput, Textarea } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../api";
import { EmptyState, PageTitle, QueryState, PICK_LIMIT } from "../components/common";
import type { User } from "../types";
import { showError } from "../notify";
import { DataTable, type Column } from "../components/DataTable";
import { withHelp } from "../components/Help";
import { DESCRIPTION_MAX, limitProps } from "../limits";

export interface QuotaLine { resource: string; used: string; limit: string; source: string }
export interface QuotaStatus { userId: string; userName?: string; exempt: boolean; lines: QuotaLine[] }
interface QuotaRule { subjectKind: "default" | "user" | "group"; subjectId: string; subjectName: string; limits: Record<string, string>; note: string }
interface QuotasResponse { rules: QuotaRule[]; usage: QuotaStatus[] }
interface UsersResponse { users: User[]; groups: string[] }

// The resources with their own field; anything else goes in "Other".
const mainResources = [
  { key: "cpu", label: "CPU (cores)", placeholder: "e.g. 4 or 500m" },
  { key: "memory", label: "Memory", placeholder: "e.g. 8Gi" },
  { key: "nvidia.com/gpu", label: "GPU (nvidia.com/gpu)", placeholder: "e.g. 1" },
  { key: "storage", label: "Volume storage", placeholder: "e.g. 50Gi" },
  { key: "apps", label: "Apps", placeholder: "e.g. 5" },
];
const mainKeys = new Set(mainResources.map((r) => r.key));

const resourceLabels: Record<string, string> = {
  cpu: "CPU", memory: "Memory", "nvidia.com/gpu": "GPU", storage: "Storage", apps: "Apps",
};

function subjectLabel(r: QuotaRule) {
  if (r.subjectKind === "default") return <b>Everyone (default)</b>;
  return <>{r.subjectKind} <b>{r.subjectName}</b></>;
}

// Admin page: maximum totals (CPU, memory, GPU, storage, apps, any extended
// resource) for the apps a user owns, per user, per group or for everyone.
export function QuotasPage() {
  const data = useQuery({ queryKey: ["admin-quotas"], queryFn: () => api.get<QuotasResponse>("/admin/quotas") });
  const users = useQuery({ queryKey: ["admin-users"], queryFn: () => api.get<UsersResponse>("/admin/users") });
  const queryClient = useQueryClient();
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["admin-quotas"] });
  const [editing, setEditing] = useState<{ rule: QuotaRule; isNew: boolean } | null>(null);

  async function remove(r: QuotaRule) {
    try {
      await api.post("/admin/quotas/remove", { subjectKind: r.subjectKind, subjectId: r.subjectId });
      await refresh();
    } catch (e) {
      showError(e);
    }
  }

  return (
    <>
      <PageTitle
        title="Quotas"
        description="How much each user or group may use in total: CPU, memory, GPU, storage, apps."
        actions={<Button onClick={() => setEditing({ isNew: true, rule: { subjectKind: "group", subjectId: "", subjectName: "", limits: {}, note: "" } })}>Add rule</Button>}
      />
      <Tabs defaultValue="rules" keepMounted={false}>
        <Tabs.List mb="md">
          <Tabs.Tab value="rules">Rules</Tabs.Tab>
          <Tabs.Tab value="usage">Usage</Tabs.Tab>
        </Tabs.List>

        <Tabs.Panel value="rules">
          <Stack>
            <Accordion variant="contained" maw={900}>
              <Accordion.Item value="how">
                <Accordion.Control>How rules combine</Accordion.Control>
                <Accordion.Panel>
            <Text size="sm" c="dimmed">
              Limits are totals over all apps a user owns. Per resource, the user's own rule wins; otherwise the most generous of
              their groups' rules; otherwise the default rule; otherwise unlimited. An app counts the larger of request and limit of
              each container, times replicas, plus its volume sizes. <code>0</code> forbids a resource (e.g. GPU 0 by default,
              GPU 2 for <code>oidc:gpu-users</code>); <code>unlimited</code> lifts a default. Admins are not limited.
            </Text>
                </Accordion.Panel>
              </Accordion.Item>
            </Accordion>
            <QueryState isLoading={data.isLoading} error={data.error}>
              {data.data?.rules.length === 0 ? (
                <EmptyState icon="⚖️" title="Nobody is limited yet">
                  Add a rule for everyone, a group (e.g. oidc:students) or one user. Only the global "max apps per user" setting applies now.
                </EmptyState>
              ) : (
                <Table.ScrollContainer minWidth={760}>
                  <DataTable id="quota-rules" columns={ruleColumns(setEditing, remove)} rows={data.data?.rules ?? []} rowKey={ruleKey} highlight={false} />
                </Table.ScrollContainer>
              )}
            </QueryState>
          </Stack>
        </Tabs.Panel>

        <Tabs.Panel value="usage">
          <QueryState isLoading={data.isLoading} error={data.error}>
            {data.data?.usage.length === 0 ? <EmptyState title="Nobody owns apps yet" /> : (
              <DataTable id="quota-usage" columns={usageColumns} rows={data.data?.usage ?? []} rowKey={usageKey} highlight={false} />
            )}
          </QueryState>
        </Tabs.Panel>
      </Tabs>
      {editing && (
        <RuleModal rule={editing.rule} isNew={editing.isNew} users={users.data?.users ?? []} groups={users.data?.groups ?? []}
          onClose={() => setEditing(null)} onSaved={() => { setEditing(null); refresh(); }} />
      )}
    </>
  );
}

/** One badge per resource: "CPU 1.5 / 4"; red when over the limit. */
export function QuotaBadges({ lines }: { lines: QuotaLine[] }) {
  if (lines.length === 0) return <Text size="sm" c="dimmed">nothing used</Text>;
  return (
    <Group gap={6}>
      {lines.map((l) => {
        const over = l.limit !== "" && l.limit !== "unlimited" && toNumber(l.used) > toNumber(l.limit);
        return (
          <Badge key={l.resource} color={over ? "red" : l.limit ? "blue" : "gray"} title={l.source ? `limit from ${l.source}` : "no limit"}>
            {resourceLabels[l.resource] ?? l.resource} {l.used}{l.limit ? ` / ${l.limit}` : ""}
          </Badge>
        );
      })}
    </Group>
  );
}

// Rough Kubernetes quantity → number, only to colour badges (the server does the real check).
function toNumber(q: string): number {
  const m = /^([0-9.]+)([a-zA-Z]*)$/.exec(q);
  if (!m) return 0;
  const units: Record<string, number> = { m: 1e-3, k: 1e3, M: 1e6, G: 1e9, T: 1e12, Ki: 1024, Mi: 1024 ** 2, Gi: 1024 ** 3, Ti: 1024 ** 4 };
  return parseFloat(m[1]) * (units[m[2]] ?? 1);
}

function RuleModal({ rule, isNew, users, groups, onClose, onSaved }: {
  rule: QuotaRule; isNew: boolean; users: User[]; groups: string[]; onClose: () => void; onSaved: () => void;
}) {
  const [kind, setKind] = useState<string | null>(rule.subjectKind);
  const [subject, setSubject] = useState<string | null>(rule.subjectId || null);
  const [limits, setLimits] = useState<Record<string, string>>(
    Object.fromEntries(mainResources.map((r) => [r.key, rule.limits[r.key] ?? ""])));
  const [other, setOther] = useState(
    Object.entries(rule.limits).filter(([k]) => !mainKeys.has(k)).map(([k, v]) => `${k}=${v}`).join("\n"));
  const [note, setNote] = useState(rule.note);

  const userOptions = users.map((u) => ({ value: u.id, label: `${u.source}:${u.username}` }));

  async function save() {
    // "Other" lines: name=value, e.g. nvidia.com/mig-1g.10gb=2
    const all: Record<string, string> = { ...limits };
    for (const line of other.split("\n")) {
      const [name, value] = line.split("=").map((s) => s?.trim());
      if (name) all[name] = value ?? "";
    }
    try {
      await api.put("/admin/quotas", { subjectKind: kind, subjectId: kind === "default" ? "" : subject, limits: all, note });
      notifications.show({ color: "green", message: "Quota rule saved" });
      onSaved();
    } catch (e) {
      showError(e);
    }
  }

  return (
    <Modal opened onClose={onClose} title={isNew ? "Add quota rule" : "Edit quota rule"} size="lg">
      <Stack>
        <Group align="flex-end" wrap="wrap">
          <Select label={withHelp("Applies to", "quotaAppliesTo")} w={170} allowDeselect={false} disabled={!isNew}
            data={[{ value: "group", label: "Group" }, { value: "user", label: "User" }, { value: "default", label: "Everyone (default)" }]}
            value={kind} onChange={(v) => { setKind(v); setSubject(null); }} />
          {kind === "group" && (
            // Free text with suggestions: a Keycloak/LDAP group may not have logged in yet.
            <Autocomplete limit={PICK_LIMIT} label="Group (e.g. oidc:gpu-users)" w={280} disabled={!isNew}
              data={groups} value={subject ?? ""} onChange={(v) => setSubject(v.trim() || null)} />
          )}
          {kind === "user" && (
            <Select limit={PICK_LIMIT} label="User" w={280} searchable disabled={!isNew} data={userOptions} value={subject} onChange={setSubject}
              nothingFoundMessage="user must have logged in once (or create a local user)" />
          )}
        </Group>
        <Text size="sm" c="dimmed">Leave a field empty for "not limited by this rule". Quantities: <code>4</code>, <code>500m</code>, <code>8Gi</code>, or <code>unlimited</code>.</Text>
        <Group grow wrap="wrap">
          {mainResources.map((r) => (
            <TextInput key={r.key} label={r.key === "cpu" ? withHelp(r.label, "quotaValues") : r.label} placeholder={r.placeholder} miw={150}
              value={limits[r.key]} onChange={(e) => setLimits({ ...limits, [r.key]: e.currentTarget.value })} />
          ))}
        </Group>
        <Textarea label="Other resources" description="One per line: name=limit, e.g. nvidia.com/mig-1g.10gb=2 or amd.com/gpu=1"
          autosize minRows={2} styles={{ input: { fontFamily: "var(--mantine-font-family-monospace)" } }} value={other} onChange={(e) => setOther(e.currentTarget.value)} />
        <TextInput {...limitProps(note, DESCRIPTION_MAX)} label="Note" placeholder="why this limit (optional)" value={note} onChange={(e) => setNote(e.currentTarget.value)} />
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>Cancel</Button>
          <Button onClick={save} disabled={kind !== "default" && !subject}>Save</Button>
        </Group>
      </Stack>
    </Modal>
  );
}

// Limits that have no column of their own, as "key=value, …".
const otherOf = (limits: Record<string, string>) =>
  Object.entries(limits).filter(([k]) => !mainKeys.has(k)).map(([k, v]) => `${k}=${v}`).join(", ");

const ruleKey = (r: QuotaRule) => r.subjectKind + ":" + r.subjectId;
const usageKey = (u: QuotaStatus) => u.userId;

// Columns of the quota rules: one per main resource, the rest under Other.
function ruleColumns(edit: (e: { rule: QuotaRule; isNew: boolean }) => void, remove: (r: QuotaRule) => void): Column<QuotaRule>[] {
  return [
    { key: "subject", name: "Applies to", sort: (r) => (r.subjectKind === "default" ? "" : `${r.subjectKind} ${r.subjectName}`), render: (r) => subjectLabel(r) },
    ...mainResources.map((m): Column<QuotaRule> => ({ key: m.key, name: resourceLabels[m.key], sort: (r) => r.limits[m.key], render: (r) => <Text ff="monospace" size="sm">{r.limits[m.key] ?? "–"}</Text> })),
    { key: "other", name: "Other", sort: (r) => otherOf(r.limits), render: (r) => <Text ff="monospace" size="sm">{otherOf(r.limits) || "–"}</Text> },
    { key: "note", name: "Note", sort: (r) => r.note, render: (r) => <Text size="sm" c="dimmed">{r.note}</Text> },
    { key: "actions", name: "", render: (r) => (
      <Group gap={4} wrap="nowrap">
        <Button size="compact-xs" variant="subtle" onClick={() => edit({ rule: r, isNew: false })}>Edit</Button>
        <ActionIcon variant="subtle" color="red" onClick={() => remove(r)} aria-label="Remove">✕</ActionIcon>
      </Group>
    ) },
  ];
}

const usageColumns: Column<QuotaStatus>[] = [
  { key: "user", name: "User", sort: (u) => u.userName, render: (u) => <>{u.userName}{u.exempt && <Text size="xs" c="dimmed">admin, not limited</Text>}</> },
  { key: "used", name: "Used / limit", render: (u) => <QuotaBadges lines={u.lines} /> },
];
