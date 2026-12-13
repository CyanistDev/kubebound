import { Alert, Badge, Center, CopyButton, Button, Group, Loader, Stack, Table, Text, Title } from "@mantine/core";
import { lazy, Suspense, useState, type ReactNode, useEffect } from "react";
import { ApiError, errorText } from "../api";
import type { RenderedOutput } from "../types";
import { loadPage } from "../staleBuild";
import { formatDate } from "../format";

/** Page header: title, one line saying what the page is for, main actions on the right. */
export function PageTitle({ title, id, description, actions }: { title: string; id?: string; description?: ReactNode; actions?: ReactNode }) {
  useEffect(() => {
    document.title = `${title} · KubeBound`;
  }, [title]);
  return (
    <Group justify="space-between" align="flex-start" mb="md" wrap="wrap" gap="sm">
      <div>
        <Title order={1} size="h2">{title}</Title>
        {id && <Text size="xs" c="dimmed" ff="monospace">id: {id}</Text>}
        {description && <Text size="sm" c="dimmed" mt={4} maw={720}>{description}</Text>}
      </div>
      {actions && <Group gap="xs">{actions}</Group>}
    </Group>
  );
}

/** Shown instead of an empty table: what will appear here, and what to do next. */
export function EmptyState({ icon, title, children, action }: { icon?: string; title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <Center py="xl">
      <Stack align="center" gap={6} maw={460} ta="center">
        {icon && <Text fz={36} lh={1}>{icon}</Text>}
        <Text fw={600}>{title}</Text>
        {children && <Text size="sm" c="dimmed">{children}</Text>}
        {action && <div style={{ marginTop: 8 }}>{action}</div>}
      </Stack>
    </Center>
  );
}

/**
 * Shows loading / error states of a query; renders children when data is ready.
 * `page` (detail pages whose title comes from the data): on an error the page still gets a heading,
 * e.g. "Catalog item not found", so it is never a page without an h1.
 */
export function QueryState({ isLoading, error, page, children }: { isLoading: boolean; error: unknown; page?: string; children: ReactNode }) {
  if (isLoading) return <Center p="xl"><Loader /></Center>;
  if (error && page) {
    const status = error instanceof ApiError ? error.status : 0;
    const title = status === 404 ? `${page} not found` : status === 403 ? `You can't open this ${page.toLowerCase()}` : `Couldn't load this ${page.toLowerCase()}`;
    return (
      <>
        <PageTitle title={title} />
        <Alert color={status === 404 || status === 403 ? "yellow" : "red"}>
          {status === 404 ? "It may have been deleted, or the link is wrong." : errorText(error)}
        </Alert>
      </>
    );
  }
  if (error) return <Alert color="red">{errorText(error)}</Alert>;
  return <>{children}</>;
}

/** Pickers with long lists (users, owners) draw only this many choices at a time; typing searches all of them. */
export const PICK_LIMIT = 100;

const CodeEditor = lazy(() => loadPage(() => import("./CodeEditor")));

export function YamlEditor({ value, onChange, readOnly, height = "420px" }: { value: string; onChange?: (v: string) => void; readOnly?: boolean; height?: string }) {
  return (
    <Suspense fallback={<Center h={height}><Loader size="sm" /></Center>}>
      <CodeEditor value={value} onChange={onChange} readOnly={readOnly} height={height} />
    </Suspense>
  );
}

/** App-page outputs; sensitive values stay hidden until revealed. */
export function OutputsTable({ outputs }: { outputs: RenderedOutput[] | null }) {
  if (!outputs || outputs.length === 0) return <Text c="dimmed" size="sm">No outputs.</Text>;
  return (
    <Table withTableBorder>
      <Table.Tbody>
        {outputs.map((o, i) => <OutputRow key={i} output={o} />)}
      </Table.Tbody>
    </Table>
  );
}

function OutputRow({ output }: { output: RenderedOutput }) {
  const [shown, setShown] = useState(!output.sensitive);
  return (
    <Table.Tr>
      <Table.Td fw={500} w="35%">{output.label}</Table.Td>
      <Table.Td style={{ wordBreak: "break-all", fontFamily: "monospace" }}>{shown ? output.value : "••••••••••••"}</Table.Td>
      <Table.Td w={150}>
        <Group gap={4} wrap="nowrap">
          {output.sensitive && <Button size="compact-xs" variant="subtle" onClick={() => setShown(!shown)}>{shown ? "Hide" : "Reveal"}</Button>}
          <CopyButton value={output.value}>{({ copied, copy }) => <Button size="compact-xs" variant="subtle" onClick={copy}>{copied ? "Copied" : "Copy"}</Button>}</CopyButton>
        </Group>
      </Table.Td>
    </Table.Tr>
  );
}

/** A date in a list cell, or — when there is none. */
export function DateCell({ iso }: { iso?: string | null }) {
  return iso ? <Text size="sm" style={{ whiteSpace: "nowrap" }}>{formatDate(iso)}</Text> : <>—</>;
}

/** Marks a built-in template or catalog item. */
export function BuiltinBadge() {
  return <Badge size="xs" variant="light" color="gray" title="Shipped with KubeBound: cannot be changed or deleted; Clone makes an editable copy">built-in</Badge>;
}

/** Top of a built-in's editor: why there is no Save or Delete. */
export function BuiltinNotice() {
  return (
    <Alert color="gray" mb="md" title="Built-in">
      Shipped with KubeBound, so it cannot be changed or deleted. Clone it to make your own; Access works as usual.
    </Alert>
  );
}
