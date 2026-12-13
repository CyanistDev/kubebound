import { Badge, Button, Group, Modal, MultiSelect, Select, Stack, TagsInput, Text, TextInput } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, errorText } from "../api";
import { useMe } from "../App";
import { BuiltinBadge, DateCell, EmptyState, PageTitle, QueryState } from "../components/common";
import { byPublishedDesc } from "../format";
import { NEWEST_PUBLISHED } from "../paging";
import { Help } from "../components/Help";
import { ExampleGallery } from "../components/ExampleGallery";
import type { Template, TemplateSpec } from "../types";
import { byId, DataTable, type Column } from "../components/DataTable";
import { KEY_NAME_MAX, limitProps } from "../limits";

const starter: Record<string, TemplateSpec> = {
  manifests: {
    engine: "manifests",
    namespace: { name: "${{ var.namespace }}", create: true },
    files: [{ name: "configmap.yaml", content: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example\ndata:\n  greeting: ${{ var.greeting | quote }}\n" }],
  },
  helm: {
    engine: "helm",
    namespace: { name: "${{ var.namespace }}", create: true },
    helm: { repo: "https://charts.example.com", chart: "my-chart", version: "1.0.0", values: "replicaCount: ${{ var.replicas }}\n" },
  },
};

export function TemplatesPage() {
  const templates = useQuery({ queryKey: ["templates"], queryFn: () => api.get<Template[]>("/templates") });
  const [opened, { open, close }] = useDisclosure();
  const [name, setName] = useState("");
  const [engine, setEngine] = useState<string>("manifests");
  const [tags, setTags] = useState<string[]>([]);
  const [tagFilter, setTagFilter] = useState<string[]>([]);
  const [search, setSearch] = useState("");
  const me = useMe();
  const [gallery, setGallery] = useState(false);
  const allTags = useMemo(() => [...new Set((templates.data ?? []).flatMap((t) => t.tags))].sort(), [templates.data]);
  const list = useMemo(() => (templates.data ?? []).filter((t) =>
    tagFilter.every((tag) => t.tags.includes(tag)) &&
    (!search || (t.name + " " + t.displayName).toLowerCase().includes(search.toLowerCase()))).sort(byPublishedDesc), [templates.data, tagFilter, search]);
  const [error, setError] = useState("");
  const navigate = useNavigate();
  const addTag = (tag: string) => setTagFilter((now) => [...new Set([...now, tag])]);
  const columns = useMemo(() => templateColumns(addTag), []);
  const queryClient = useQueryClient();

  async function create() {
    setError("");
    try {
      const t = await api.post<Template>("/templates", { name, displayName: name, tags, spec: starter[engine] });
      await queryClient.invalidateQueries({ queryKey: ["templates"] });
      navigate(`/admin/templates/${t.id}`);
    } catch (e) {
      setError(errorText(e));
    }
  }

  return (
    <>
      <PageTitle title="Templates" description="The Kubernetes YAML or Helm chart behind catalog items. Write it once; catalog items decide what users may choose."
        actions={me.data?.canCreateTemplates && <>
          {me.data?.isAdmin && (templates.data?.length ?? 0) > 0 && <Button variant="default" onClick={() => setGallery(true)}>From an example</Button>}
          <Button onClick={open}>New template</Button>
        </>} />
      <QueryState isLoading={templates.isLoading} error={templates.error}>
        {templates.data?.length === 0 ? (
          <Stack>
            <EmptyState icon="🧩" title="No templates yet">
              Start from a ready-made example below, or write your own with New template. The template guide explains the placeholders.
            </EmptyState>
            {me.data?.isAdmin && <ExampleGallery />}
          </Stack>
        ) : (
          <DataTable id="templates" columns={columns} rows={list} rowKey={byId} defaultSort={NEWEST_PUBLISHED} toolbar={<>
            <TextInput placeholder="Search" value={search} onChange={(e) => setSearch(e.currentTarget.value)} w={220} />
            <MultiSelect placeholder="Filter by tags" data={allTags} value={tagFilter} onChange={setTagFilter} clearable searchable w={320} />
          </>} />
        )}
        {list.length === 0 && (templates.data?.length ?? 0) > 0 && <EmptyState title="No template matches the search or tags." />}
      </QueryState>
      <Modal opened={gallery} onClose={() => setGallery(false)} title="Start from an example" size="xl">
        <ExampleGallery />
      </Modal>

      <Modal opened={opened} onClose={close} title="New template">
        <Stack>
          <TextInput {...limitProps(name, KEY_NAME_MAX)} label="Name" description="lowercase letters, digits and -" value={name} onChange={(e) => setName(e.currentTarget.value)} error={error || undefined} data-autofocus />
          <TagsInput label="Tags" description="e.g. gpu, database" value={tags} onChange={setTags} />
          <Select label="Engine" data={[{ value: "manifests", label: "Kubernetes YAML" }, { value: "helm", label: "Helm chart (extra values file)" }]} value={engine} onChange={(v) => setEngine(v ?? "manifests")} allowDeselect={false} />
          <Button onClick={create} disabled={!name}>Create</Button>
        </Stack>
      </Modal>
    </>
  );
}

// Columns of the template list; ID, Version by and Created are off until turned on in the Columns menu.
function templateColumns(addTag: (tag: string) => void): Column<Template>[] {
  return [
    { key: "name", name: "Name", sort: (t) => t.name, render: (t) => (
      <Group gap={6} wrap="nowrap"><Link to={`/admin/templates/${t.id}`} title={`id: ${t.id}`}>{t.name}</Link>{t.builtin && <BuiltinBadge />}</Group>
    ) },
    { key: "id", name: "ID", sort: (t) => t.id, off: true, render: (t) => <Text size="xs" ff="monospace" c="dimmed" style={{ whiteSpace: "nowrap" }}>{t.id}</Text> },
    { key: "displayName", name: "Display name", sort: (t) => t.displayName, render: (t) => t.displayName },
    { key: "tags", name: "Tags", sort: (t) => t.tags.join(" "), render: (t) => (
      <Group gap={4}>{t.tags.map((tag) => <Badge key={tag} variant="outline" size="sm" style={{ cursor: "pointer" }} onClick={() => addTag(tag)}>{tag}</Badge>)}</Group>
    ) },
    { key: "published", name: "Published", sort: (t) => t.publishedVersion || null, help: <Help id="templateVersions" topic="Published and draft" />,
      render: (t) => t.publishedVersion ? <Badge color="green">v{t.publishedVersion}</Badge> : <Badge color="gray">none</Badge> },
    { key: "draft", name: "Draft", sort: (t) => t.draftVersion || null, render: (t) => t.draftVersion ? <Badge color="yellow">v{t.draftVersion}</Badge> : "—" },
    { key: "versionBy", name: "Version by", sort: (t) => t.versionBy, off: true, render: (t) => t.versionBy || "—" },
    { key: "versionAt", name: "Created", sort: (t) => t.versionAt, off: true, render: (t) => <DateCell iso={t.versionAt} /> },
    { key: "publishedAt", name: "Published on", sort: (t) => t.publishedAt, render: (t) => <DateCell iso={t.publishedAt} /> },
  ];
}

