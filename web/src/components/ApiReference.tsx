import { Alert, Badge, Code, CopyButton, Button, Group, Paper, Stack, Table, Text, TextInput, Title, UnstyledButton } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { Fragment, useMemo, useState } from "react";
import { api } from "../api";
import { QueryState } from "./common";

interface Op {
  summary?: string;
  description?: string;
  tags: string[];
  parameters?: { name: string; in: "path" | "query"; description?: string }[];
  "x-kubebound-access"?: string;
  "x-kubebound-status"?: number;
  "x-kubebound-example-query"?: string;
  "x-kubebound-curl-extra"?: string;
  "x-kubebound-session-only"?: boolean;
  "x-kubebound-browser-only"?: boolean;
  "x-kubebound-body"?: string;
  "x-kubebound-response"?: string;
}
interface OpenAPI { paths: Record<string, Record<string, Op>> }
interface Row { method: string; path: string; op: Op }

// Where to find the value for a {param} in a path.
function idHint(path: string, param: string): string {
  if (param === "name" && path.startsWith("/admin/clusters")) return "cluster name from GET /admin/clusters";
  if (param === "name" && path.startsWith("/admin/examples")) return "example name from GET /admin/examples";
  if (param === "name") return "file name";
  const sources: [string, string][] = [
    ["/catalog/", "id from GET /catalog"], ["/apps/", "id from GET /apps"], ["/templates/", "id from GET /templates"],
    ["/catalog-items/", "id from GET /catalog-items"], ["/admin/users/", "id from GET /admin/users"], ["/me/api-keys/", "id from GET /me/api-keys"],
    ["/admin/api-keys/", "id from GET /admin/api-keys"], ["/admin/lifecycle/", "id from GET /admin/lifecycle/policies"],
    ["/helm-charts/", "id from GET /helm-charts"],
  ];
  return sources.find(([prefix]) => path.startsWith(prefix))?.[1] ?? "id";
}

// Pretty-print JSON examples; keep other text (examples with … are not strict JSON).
function pretty(text?: string): string {
  if (!text) return "";
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
}

function curlFor(base: string, row: Row): string {
  const { op } = row;
  const url = base + row.path.replace(/\{(\w+)\}/g, "<$1>") + (op["x-kubebound-example-query"] ?? "");
  const lines = [row.method === "GET" ? `curl "${url}"` : `curl -X ${row.method} "${url}"`];
  if (op["x-kubebound-access"] !== "public (no login)") lines.push(`-H "Authorization: Bearer $KUBEBOUND_KEY"`);
  const body = op["x-kubebound-body"];
  if (body) {
    lines.push(`-H "Content-Type: application/json"`);
    lines.push(`-d '${pretty(body).replace(/'/g, "'\\''")}'`);
  }
  if (op["x-kubebound-curl-extra"]) lines.push(op["x-kubebound-curl-extra"]);
  return lines.join(" \\\n  ");
}

/** Inline `code` and *emphasis* in descriptions. */
function Rich({ text }: { text: string }) {
  const parts = text.split(/(`[^`]+`|\*[^*]+\*)/g);
  return (
    <>
      {parts.map((p, i) =>
        p.startsWith("`") ? <Code key={i}>{p.slice(1, -1)}</Code> : p.startsWith("*") && p.length > 2 ? <em key={i}>{p.slice(1, -1)}</em> : <Fragment key={i}>{p}</Fragment>,
      )}
    </>
  );
}

const methodColor = (m: string) => (m === "GET" ? "green" : m === "DELETE" ? "red" : m === "PUT" ? "orange" : "blue");

function Block({ title, text }: { title: string; text: string }) {
  return (
    <div>
      <Group justify="space-between" mb={4}>
        <Text size="sm" fw={600}>{title}</Text>
        <CopyButton value={text}>{({ copied, copy }) => <Button size="compact-xs" variant="subtle" onClick={copy}>{copied ? "Copied" : "Copy"}</Button>}</CopyButton>
      </Group>
      <Code block style={{ whiteSpace: "pre-wrap", wordBreak: "break-word", fontSize: 12 }}>{text}</Code>
    </div>
  );
}

function Details({ row, base }: { row: Row; base: string }) {
  const { op } = row;
  const pathParams = (op.parameters ?? []).filter((p) => p.in === "path");
  const query = (op.parameters ?? []).filter((p) => p.in === "query");
  const status = op["x-kubebound-status"] ?? 200;
  return (
    <Stack gap="sm" p="sm">
      <Text size="sm" style={{ whiteSpace: "pre-wrap" }}><Rich text={(op.description ?? "").split("\n\nWho may call it:")[0]} /></Text>
      <Group gap="xs">
        <Text size="xs" c="dimmed">Who may call it:</Text>
        <Badge variant="light" size="sm">{op["x-kubebound-access"]}</Badge>
        <Text size="xs" c="dimmed">Success:</Text>
        <Badge variant="outline" size="sm">{status}</Badge>
      </Group>
      {op["x-kubebound-session-only"] && <Alert color="orange" p="xs">Only with a login session (the browser UI). API keys are refused for this endpoint.</Alert>}
      {op["x-kubebound-browser-only"] && <Alert color="gray" p="xs">Opened by the browser during login; not for scripts.</Alert>}
      {(pathParams.length > 0 || query.length > 0) && (
        <Table withTableBorder fz="sm" w="auto">
          <Table.Tbody>
            {pathParams.map((p) => (
              <Table.Tr key={p.name}><Table.Td><Code>{`<${p.name}>`}</Code></Table.Td><Table.Td>in the path: {idHint(row.path, p.name)}</Table.Td></Table.Tr>
            ))}
            {query.map((p) => (
              <Table.Tr key={p.name}><Table.Td><Code>?{p.name}=</Code></Table.Td><Table.Td>{p.description}</Table.Td></Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      )}
      {!op["x-kubebound-browser-only"] && <Block title="Example" text={curlFor(base, row)} />}
      {op["x-kubebound-body"] && <Block title="Request body" text={pretty(op["x-kubebound-body"])} />}
      {op["x-kubebound-response"] && <Block title={`Response (${status})`} text={pretty(op["x-kubebound-response"])} />}
    </Stack>
  );
}

/** Every endpoint with its description; a row opens to a ready-to-use example. */
export function ApiReference() {
  const spec = useQuery({ queryKey: ["openapi"], queryFn: () => api.get<OpenAPI>("/api-docs/openapi.json") });
  const [filter, setFilter] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const base = `${window.location.origin}/api/v1`;
  const rows = useMemo(() => {
    const out: Row[] = [];
    for (const [path, ops] of Object.entries(spec.data?.paths ?? {})) {
      for (const [method, op] of Object.entries(ops)) out.push({ method: method.toUpperCase(), path, op });
    }
    out.sort((a, b) => a.path.localeCompare(b.path) || a.method.localeCompare(b.method));
    const f = filter.toLowerCase();
    return out.filter((r) => !f || `${r.method} ${r.path} ${r.op.description ?? ""}`.toLowerCase().includes(f));
  }, [spec.data, filter]);

  return (
    <Stack maw={1100}>
      <Paper withBorder p="md">
        <Title order={5} mb="xs">Quick start</Title>
        <Text size="sm" mb="xs">Create a key under <b>My API keys</b>, then set it once in your shell. Every example below uses it.</Text>
        <Code block>{`export KUBEBOUND_KEY=kb_…   # your key

# who am I?
curl -H "Authorization: Bearer $KUBEBOUND_KEY" ${base}/auth/me`}</Code>
        <Text size="sm" mt="xs">
          Click an endpoint to see its example. Replace <Code>{"<id>"}</Code> parts with real ids (the row says where to get them).
          Endpoints you may not use answer 403, the same as in the UI. Machine-readable: <a href="/api/v1/api-docs/openapi.json" target="_blank" rel="noreferrer">OpenAPI 3</a>.
        </Text>
      </Paper>
      <TextInput placeholder="Filter endpoints…" value={filter} onChange={(e) => setFilter(e.currentTarget.value)} maw={360} />
      <QueryState isLoading={spec.isLoading} error={spec.error}>
        <Table.ScrollContainer minWidth={760}>
          <Table withTableBorder highlightOnHover>
            <Table.Thead><Table.Tr><Table.Th w={90}>Method</Table.Th><Table.Th w={320}>Path</Table.Th><Table.Th>Description</Table.Th></Table.Tr></Table.Thead>
            <Table.Tbody>
              {rows.map((r) => {
                const key = r.method + " " + r.path;
                const isOpen = open === key;
                return (
                  <Fragment key={key}>
                    <Table.Tr onClick={() => setOpen(isOpen ? null : key)} style={{ cursor: "pointer" }}>
                      <Table.Td><Badge variant="light" color={methodColor(r.method)}>{r.method}</Badge></Table.Td>
                      <Table.Td ff="monospace" style={{ wordBreak: "break-all" }}>
                        <UnstyledButton aria-expanded={isOpen} style={{ fontFamily: "inherit", fontSize: "inherit" }}>{isOpen ? "▾ " : "▸ "}{r.path}</UnstyledButton>
                      </Table.Td>
                      <Table.Td><Rich text={r.op.summary ?? ""} /></Table.Td>
                    </Table.Tr>
                    {isOpen && (
                      <Table.Tr>
                        <Table.Td colSpan={3} style={{ background: "var(--mantine-color-default-hover)" }}><Details row={r} base={base} /></Table.Td>
                      </Table.Tr>
                    )}
                  </Fragment>
                );
              })}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      </QueryState>
    </Stack>
  );
}
