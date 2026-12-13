import { Badge, Button, Select, Text, Group } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { useMe } from "../App";
import { BuiltinBadge, DateCell, EmptyState, PageTitle, QueryState, PICK_LIMIT } from "../components/common";
import { byPublishedDesc } from "../format";
import { NEWEST_PUBLISHED } from "../paging";
import { Help } from "../components/Help";
import { SkuWizard } from "../components/SkuWizard";
import type { SKU } from "../types";
import { byId, DataTable, type Column } from "../components/DataTable";

export function SkusPage() {
  const skus = useQuery({ queryKey: ["skus"], queryFn: () => api.get<SKU[]>("/catalog-items") });
  const [opened, { open, close }] = useDisclosure();
  const [templateFilter, setTemplateFilter] = useState<string | null>(null);
  const me = useMe();
  const templateNames = useMemo(() => [...new Set((skus.data ?? []).map((s) => s.templateName))].sort(), [skus.data]);
  const list = useMemo(() => (skus.data ?? []).filter((s) => !templateFilter || s.templateName === templateFilter).sort(byPublishedDesc), [skus.data, templateFilter]);


  return (
    <>
      <PageTitle title="Catalog items" description="Each item is a template plus the short form users fill in, and who may use it." actions={<>
        <Select limit={PICK_LIMIT} size="xs" w={220} placeholder="All templates" data={templateNames} value={templateFilter} onChange={setTemplateFilter} clearable searchable />
        {me.data?.canCreateCatalogItems && <Button onClick={open}>New catalog item</Button>}
      </>} />
      <QueryState isLoading={skus.isLoading} error={skus.error}>
        {(skus.data ?? []).length === 0 ? (
          <EmptyState icon="🧾" title="No catalog items yet" action={me.data?.canCreateCatalogItems && <Button onClick={open}>New catalog item</Button>}>
            A catalog item turns a published template into something users can deploy: which fields users fill in, the defaults, and who may use it.
          </EmptyState>
        ) : (
        <DataTable id="catalog-items" columns={columns} rows={list} rowKey={byId} defaultSort={NEWEST_PUBLISHED} />
        )}
      </QueryState>

      {opened && <SkuWizard onClose={close} />}
    </>
  );
}

// Columns of the catalog-item list; the last three are off until turned on in the Columns menu.
const columns: Column<SKU>[] = [
  { key: "item", name: "Item", sort: (s) => s.displayName || s.name, render: (s) => <>
    <Group gap={6} wrap="nowrap"><Link to={`/admin/catalog-items/${s.id}`} title={`id: ${s.id}`}>{s.displayName || s.name}</Link>{s.builtin && <BuiltinBadge />}</Group>
    <Text size="xs" c="dimmed" ff="monospace">{s.name}</Text>
  </> },
  { key: "id", name: "ID", sort: (s) => s.id, off: true, render: (s) => <Text size="xs" ff="monospace" c="dimmed" style={{ whiteSpace: "nowrap" }}>{s.id}</Text> },
  { key: "template", name: "Template", sort: (s) => `${s.templateName} v${s.templateVersion}`, render: (s) => `${s.templateName} v${s.templateVersion}` },
  { key: "status", name: "Status", sort: (s) => (s.published ? "in catalog" : "not published"), help: <Help id="itemStatus" topic="Status" />,
    render: (s) => s.published ? <Badge color="green">in catalog</Badge> : <Badge color="gray">not published</Badge> },
  { key: "createdBy", name: "Created by", sort: (s) => s.createdByName, off: true, render: (s) => s.createdByName || "—" },
  { key: "createdAt", name: "Created", sort: (s) => s.createdAt, off: true, render: (s) => <DateCell iso={s.createdAt} /> },
  { key: "publishedAt", name: "Published on", sort: (s) => s.publishedAt, render: (s) => <DateCell iso={s.publishedAt} /> },
];
