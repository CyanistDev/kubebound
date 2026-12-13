import { ActionIcon, Alert, Badge, Box, Button, Checkbox, Code, Grid, Group, Modal, Paper, Select, Stack, Switch, Tabs, TagsInput, Text, TextInput, Textarea, Title, Tooltip, UnstyledButton } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { memo, useDeferredValue, useEffect, useState, type ReactNode } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, errorText } from "../api";
import { DynamicForm, defaultAnswers, visibleAnswers, type Answers } from "../components/DynamicForm";
import { FieldEditor } from "../components/FieldEditor";
import { followDefaults } from "../formPreview";
import { GrantsEditor } from "../components/GrantsEditor";
import { BuiltinNotice } from "../components/common";
import { OutputsTable, PageTitle, QueryState, YamlEditor } from "../components/common";
import { SHOWN_KINDS, type Field, type Form, type PreviewResult, type PublicField, type SKU, type SKUDetail, type SKUSettings, type TemplateDetail } from "../types";
import { showError } from "../notify";
import { withHelp } from "../components/Help";
import { DESCRIPTION_MAX, KEY_NAME_MAX, NAME_MAX, limitProps } from "../limits";

export function FormCreatorPage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const detail = useQuery({ queryKey: ["sku", id], queryFn: () => api.get<SKUDetail>(`/catalog-items/${id}`) });
  const templateId = detail.data?.templateId;
  const template = useQuery({ queryKey: ["template", templateId], queryFn: () => api.get<TemplateDetail>(`/templates/${templateId}`), enabled: !!templateId });
  const charsets = useQuery({ queryKey: ["charsets"], queryFn: () => api.get<Record<string, string>>("/admin/charsets").catch(() => ({})) });
  // Cluster names as suggestions (admin-only list; template authors can still type names).
  const clusterNames = useQuery({ queryKey: ["clusters", "names"], queryFn: () => api.get<{ name: string }[]>("/admin/clusters").then((l) => l.map((c) => c.name)).catch(() => [] as string[]) });

  const [displayName, setDisplayName] = useState("");
  const [description, setDescription] = useState("");
  const [version, setVersion] = useState(0);
  const [form, setForm] = useState<Form>({ fields: [] });
  const [settings, setSettings] = useState<SKUSettings>({});
  const [cloneOpen, clone] = useDisclosure();
  const [cloneName, setCloneName] = useState("");
  const [openField, setOpenField] = useState<string | null>(null);

  useEffect(() => {
    const d = detail.data;
    if (!d) return;
    setDisplayName(d.displayName);
    setDescription(d.description);
    setVersion(d.templateVersion);
    setForm({ fields: d.form.fields ?? [], outputs: d.form.outputs ?? [] });
    setSettings(d.settings ?? {});
  }, [detail.data]);

  const d = detail.data;
  const fields = form.fields;
  const configured = new Set(fields.map((f) => f.variable));
  const missing = (d?.variables ?? []).filter((v) => !configured.has(v));
  const unused = new Set(fields.map((f) => f.variable).filter((v) => !(d?.variables ?? []).includes(v)));

  // The preview beside the form follows a moment later, so typing in the form stays quick.
  const previewForm = useDeferredValue(form);
  const setField = (i: number, f: Field) => setForm({ ...form, fields: fields.map((x, j) => (j === i ? f : x)) });
  const removeField = (i: number) => setForm({ ...form, fields: fields.filter((_, j) => j !== i) });
  const moveField = (i: number, delta: number) => {
    const j = i + delta;
    if (j < 0 || j >= fields.length) return;
    const next = [...fields];
    [next[i], next[j]] = [next[j], next[i]];
    setForm({ ...form, fields: next });
  };
  const addField = (variable: string) => setForm({ ...form, fields: [...fields, { variable, kind: "text", label: variable }] });

  async function save(): Promise<boolean> {
    try {
      const result = await api.put<SKUDetail>(`/catalog-items/${id}`, { displayName, description, templateVersion: version, form, settings });
      queryClient.setQueryData(["sku", id], result);
      await queryClient.invalidateQueries({ queryKey: ["skus"] });
      return true;
    } catch (e) {
      showError(e);
      return false;
    }
  }

  /** Save as draft: saving always takes the item out of the catalog until it is published again. */
  async function saveDraft() {
    if (await save()) {
      notifications.show({ color: d?.published ? "orange" : "green", message: d?.published ? "Saved as draft: the item is out of the catalog until you publish it again" : "Saved" });
    }
  }

  async function publish(on: boolean) {
    if (on && !(await save())) return;
    try {
      const result = await api.post<SKUDetail>(`/catalog-items/${id}/${on ? "publish" : "unpublish"}`);
      queryClient.setQueryData(["sku", id], result);
      await queryClient.invalidateQueries({ queryKey: ["skus"] });
      if (on && result.warnings) {
        notifications.show({ color: "yellow", autoClose: 10000, title: "Published, but check the warning",
          message: "Users who keep the defaults would get an error; see the warning at the top." });
      } else {
        notifications.show({ color: "green", message: on ? "Published to the catalog" : "Removed from the catalog" });
      }
    } catch (e) {
      showError(e);
    }
  }

  async function doDelete() {
    if (!window.confirm(`Delete catalog item ${d?.name}? It is refused while apps from it exist.`)) return;
    try {
      await api.delete(`/catalog-items/${id}`);
      await queryClient.invalidateQueries({ queryKey: ["skus"] });
      notifications.show({ color: "green", message: "Catalog item deleted" });
      navigate("/admin/catalog-items");
    } catch (e) {
      showError(e);
    }
  }

  async function doClone() {
    try {
      const sku = await api.post<SKU>(`/catalog-items/${id}/clone`, { name: cloneName });
      clone.close();
      navigate(`/admin/catalog-items/${sku.id}`);
    } catch (e) {
      showError(e);
    }
  }

  const publishedVersions = (template.data?.versions ?? []).filter((v) => v.publishedAt).map((v) => ({ value: String(v.version), label: `v${v.version}` }));

  return (
    <QueryState isLoading={detail.isLoading} error={detail.error} page="Catalog item">
      {d && (
        <>
          <PageTitle
            title={d.displayName || d.name}
            id={d.id}
            description="What users see when they deploy this item (Form, with a live preview), and the rules around it (Settings, Access)."
            actions={d.builtin ? <Button variant="default" onClick={clone.open}>Clone</Button> : <>
              <Button variant="subtle" color="red" onClick={doDelete}>Delete</Button>
              <Button variant="default" onClick={clone.open}>Clone</Button>
              {d.published && <Button color="orange" variant="light" onClick={() => publish(false)}>Unpublish</Button>}
              <Tooltip label={d.published ? "Saving takes the item out of the catalog until you publish it again" : "Keep working; users don't see it yet"} withArrow>
                <Button variant="default" onClick={saveDraft}>Save as draft</Button>
              </Tooltip>
              <Button onClick={() => publish(true)}>Save &amp; publish</Button>
            </>}
          />
          {d.builtin && <BuiltinNotice />}
          <Group gap="xs" mb="md">
            {d.published ? <Badge color="green">in catalog</Badge> : <Badge color="gray">not published</Badge>}
            <Text size="sm" c="dimmed">{d.name} · template {d.templateName} v{d.templateVersion}</Text>
          </Group>
          {d.problems && <Alert color="orange" mb="md" title="Must be fixed before publishing (saved version)"><pre style={{ whiteSpace: "pre-wrap", margin: 0 }}>{d.problems}</pre></Alert>}
          {d.warnings && (
            <Alert color="yellow" mb="md" title="Warning: users who keep the defaults would get an error (saved version)">
              <pre style={{ whiteSpace: "pre-wrap", margin: 0 }}>{d.warnings}</pre>
              <Text size="sm" mt="xs">Publishing is still allowed. Give the field a default, make it required, or handle an empty value in the template.</Text>
            </Alert>
          )}

          <Tabs defaultValue="form" keepMounted={false}>
            <Tabs.List mb="md">
              <Tabs.Tab value="form">Form</Tabs.Tab>
              <Tabs.Tab value="settings">Settings</Tabs.Tab>
              <Tabs.Tab value="access">Access</Tabs.Tab>
            </Tabs.List>

            <Tabs.Panel value="form">
              <Grid gutter="lg">
              <Grid.Col span={{ base: 12, md: 6 }}>
              <Stack>
                {missing.length > 0 && (
                  <Alert color="yellow" title="Variables not configured yet">
                    <Group gap="xs">
                      {missing.map((v) => <Button key={v} size="compact-sm" variant="light" onClick={() => addField(v)}>+ var.{v}</Button>)}
                    </Group>
                  </Alert>
                )}
                <Paper withBorder>
                  {fields.length === 0 && <Text size="sm" c="dimmed" p="md">No fields yet; add the template's variables above.</Text>}
                  {fields.map((f, i) => (
                    <FieldRow key={f.variable} field={f} index={i} count={fields.length} open={openField === f.variable}
                      unused={unused.has(f.variable)} templateVersion={d.templateVersion}
                      onToggle={() => setOpenField(openField === f.variable ? null : f.variable)} onMove={(delta) => moveField(i, delta)}>
                      <FieldEditor field={f} charsets={Object.keys(charsets.data ?? {})} onChange={(nf) => setField(i, nf)}
                        onRemove={() => { removeField(i); setOpenField(null); }} />
                    </FieldRow>
                  ))}
                </Paper>
                <OutputsEditor form={form} onChange={setForm} />
              </Stack>
              </Grid.Col>
              <Grid.Col span={{ base: 12, md: 6 }}>
                <PreviewPanel catalogItemId={id!} form={previewForm} />
              </Grid.Col>
              </Grid>
            </Tabs.Panel>

            <Tabs.Panel value="settings">
              <Paper withBorder p="md" maw={720}>
                <Stack>
                  <TextInput {...limitProps(displayName, NAME_MAX)} label="Display name (catalog)" value={displayName} onChange={(e) => setDisplayName(e.currentTarget.value)} />
                  <Group grow>
                    <TextInput label="Icon" description="an emoji or up to 4 characters" placeholder="🐘" value={settings.icon ?? ""}
                      onChange={(e) => setSettings({ ...settings, icon: e.currentTarget.value || undefined })} />
                    <TextInput label="Category" description="groups items in the catalog" placeholder="Databases" value={settings.category ?? ""}
                      onChange={(e) => setSettings({ ...settings, category: e.currentTarget.value || undefined })} />
                  </Group>
                  <Textarea {...limitProps(description, DESCRIPTION_MAX)} label="Description" autosize minRows={2} value={description} onChange={(e) => setDescription(e.currentTarget.value)} />
                  <Select label={withHelp("Template version", "templateVersion")} description="save to load the variables of another version" data={publishedVersions} value={String(version)} onChange={(v) => v && setVersion(Number(v))} allowDeselect={false} />
                  <TagsInput label={withHelp("Clusters", "clusters")} description="empty = all clusters; users pick one if there are several" data={clusterNames.data ?? []} value={settings.clusters ?? []} onChange={(clusters) => setSettings({ ...settings, clusters })} />
                  <Group grow>
                    <TextInput label={withHelp("Lifetime: default", "lifetimeDefault")} description="new apps expire after this (12h, 7d, 2w); empty = never" placeholder="e.g. 7d" value={settings.ttl?.default ?? ""} onChange={(e) => setSettings({ ...settings, ttl: { ...settings.ttl, default: e.currentTarget.value || undefined } })} />
                    <TextInput label={withHelp("Lifetime: max", "lifetimeMax")} description="owners can extend up to this, counted from now" placeholder="e.g. 30d" value={settings.ttl?.max ?? ""} onChange={(e) => setSettings({ ...settings, ttl: { ...settings.ttl, max: e.currentTarget.value || undefined } })} />
                    <Select label={withHelp("On expiry", "onExpiry")} description="delete removes volumes too" placeholder="disable" data={["disable", "delete"]} value={settings.ttl?.onExpiry ?? null} onChange={(v) => setSettings({ ...settings, ttl: { ...settings.ttl, onExpiry: v ?? undefined } })} clearable />
                  </Group>
                  <Group grow align="flex-start">
                    <TextInput label={withHelp("Public URL: service", "publicUrl")} description="Service name as rendered (e.g. web); empty = no URL. Host: <namespace>.<cluster app domain>"
                      value={settings.publicUrl?.service ?? ""}
                      onChange={(e) => setSettings({ ...settings, publicUrl: e.currentTarget.value ? { service: e.currentTarget.value, port: settings.publicUrl?.port ?? 80, path: settings.publicUrl?.path } : undefined })} />
                    <TextInput label="Port" type="number" disabled={!settings.publicUrl} value={String(settings.publicUrl?.port ?? 80)}
                      onChange={(e) => settings.publicUrl && setSettings({ ...settings, publicUrl: { ...settings.publicUrl, port: Number(e.currentTarget.value) } })} />
                    <TextInput label="Path" placeholder="/" disabled={!settings.publicUrl} value={settings.publicUrl?.path ?? ""}
                      onChange={(e) => settings.publicUrl && setSettings({ ...settings, publicUrl: { ...settings.publicUrl, path: e.currentTarget.value || undefined } })} />
                  </Group>
                  <Switch label="Require approval" description="deploys wait until an approver (or an admin) says yes"
                    checked={!!settings.approval?.enabled}
                    onChange={(e) => setSettings({ ...settings, approval: { approvers: settings.approval?.approvers ?? [], when: settings.approval?.when, enabled: e.currentTarget.checked } })} />
                  {settings.approval?.enabled && (
                    <>
                      <TagsInput label={withHelp("Approvers", "approvers")} description="groups (e.g. ldap:DB-Admins, oidc:leads) or users as user:<username>; admins can always approve"
                        value={settings.approval.approvers ?? []} onChange={(approvers) => setSettings({ ...settings, approval: { ...settings.approval!, approvers } })} />
                      <TextInput label={withHelp("Only when", "approvalWhen")} description='condition on the answers, e.g. var.gpu != "" or var.diskSize == "100Gi"; empty = every deploy'
                        value={settings.approval.when ?? ""} onChange={(e) => setSettings({ ...settings, approval: { ...settings.approval!, when: e.currentTarget.value || undefined } })} />
                    </>
                  )}
                </Stack>
              </Paper>
            </Tabs.Panel>

            <Tabs.Panel value="access">
              <Paper withBorder p="md" maw={720}>
                <GrantsEditor title="Who may deploy this item"
                  help="deploy = sees it in the catalog and can create apps; edit = can change this item. Admins can always do both."
                  levels={[{ value: "deploy", label: "deploy" }, { value: "edit", label: "edit" }]}
                  initial={d.grants ?? []} save={(grants) => api.put(`/catalog-items/${id}/grants`, { grants })} />
              </Paper>
            </Tabs.Panel>
          </Tabs>

          <Modal opened={cloneOpen} onClose={clone.close} title="Clone this catalog item">
            <Stack>
              <TextInput {...limitProps(cloneName, KEY_NAME_MAX)} label="New name" value={cloneName} onChange={(e) => setCloneName(e.currentTarget.value)} data-autofocus />
              <Button onClick={doClone} disabled={!cloneName}>Clone</Button>
            </Stack>
          </Modal>
        </>
      )}
    </QueryState>
  );
}

function OutputsEditor({ form, onChange }: { form: Form; onChange: (f: Form) => void }) {
  const outputs = form.outputs ?? [];
  const set = (i: number, patch: Partial<NonNullable<Form["outputs"]>[number]>) => onChange({ ...form, outputs: outputs.map((o, j) => (j === i ? { ...o, ...patch } : o)) });
  return (
    <Paper withBorder p="md">
      <Title order={6}>Extra lines on the app page</Title>
      <Text size="xs" c="dimmed" mb="sm">Text with placeholders, e.g. <Code>{"https://${{ app.namespace }}.apps.example.com"}</Code></Text>
      <Stack gap="xs">
        {outputs.map((o, i) => (
          <Group key={i} gap="xs" wrap="nowrap">
            <TextInput placeholder="Label" value={o.label} onChange={(e) => set(i, { label: e.currentTarget.value })} w={200} />
            <TextInput placeholder="Value" value={o.value} onChange={(e) => set(i, { value: e.currentTarget.value })} style={{ flex: 1 }} styles={{ input: { fontFamily: "monospace" } }} />
            <Checkbox label="Sensitive" checked={!!o.sensitive} onChange={(e) => set(i, { sensitive: e.currentTarget.checked })} />
            <ActionIcon variant="subtle" color="red" onClick={() => onChange({ ...form, outputs: outputs.filter((_, j) => j !== i) })} aria-label="Remove">✕</ActionIcon>
          </Group>
        ))}
        <Button size="compact-sm" variant="light" w="fit-content" onClick={() => onChange({ ...form, outputs: [...outputs, { label: "", value: "" }] })}>Add line</Button>
      </Stack>
    </Paper>
  );
}

/** Live preview of the current (unsaved) form; "Render YAML" renders it with these answers on the server. */
const PreviewPanel = memo(function PreviewPanel({ catalogItemId, form }: { catalogItemId: string; form: Form }) {
  const shownFields: PublicField[] = form.fields.filter((f) => SHOWN_KINDS.includes(f.kind)).map((f) => ({ ...f, label: f.label || f.variable }));
  const [answers, setAnswers] = useState<Answers>(() => defaultAnswers(shownFields));
  // Changed defaults show at once; answers the author typed stay (followDefaults).
  // Every shown field, with its default or undefined, so answers to fields without a default are kept too.
  const defaults: Answers = Object.fromEntries(shownFields.map((f) => [f.variable, defaultAnswers([f])[f.variable]]));
  const defaultsKey = JSON.stringify(shownFields.map((f) => [f.variable, defaults[f.variable] ?? null]));
  const [lastDefaults, setLastDefaults] = useState(defaultsKey);
  if (lastDefaults !== defaultsKey) {
    setLastDefaults(defaultsKey);
    const old = Object.fromEntries((JSON.parse(lastDefaults) as [string, unknown][]).map(([k, v]) => [k, v ?? undefined]));
    setAnswers(followDefaults(answers, old, defaults));
  }
  const [result, setResult] = useState<PreviewResult | null>(null);
  const [error, setError] = useState("");

  async function preview() {
    setError("");
    try {
      setResult(await api.post<PreviewResult>(`/catalog-items/${catalogItemId}/preview`, { answers: visibleAnswers(shownFields, answers), form }));
    } catch (e) {
      setError(errorText(e));
    }
  }

  return (
    <Stack style={{ position: "sticky", top: 76 }}>
        <Paper withBorder p="md">
          <Title order={2} size="h5" mb="sm">What the user sees</Title>
          {shownFields.length === 0 ? <Text size="sm" c="dimmed">No fields are shown to the user.</Text> : (
            <DynamicForm fields={shownFields} values={answers} onChange={setAnswers} errors={result?.fields} />
          )}
          <Button mt="md" variant="default" onClick={preview}>Render YAML</Button>
          <Text size="xs" c="dimmed" mt="xs">Random values are throwaway. The item's first cluster is asked (dry run, nothing changes) whether it would accept the YAML.</Text>
        </Paper>
        <Stack>
          {error && <Alert color="red">{error}</Alert>}
          {result?.problems && <Alert color="red" title="Problem"><pre style={{ whiteSpace: "pre-wrap", margin: 0 }}>{result.problems}</pre></Alert>}
          {result?.fields && <Alert color="orange">Some answers are not valid (marked in the form).</Alert>}
          {result && !result.fields && (
            <>
              <Group gap="xs"><Text size="sm">Namespace:</Text><Code>{result.namespace}</Code>{result.manifests && !result.problems && <Badge>{result.objects} objects passed the safety checks</Badge>}</Group>
              {result.clusterCheck && (
                <Text size="sm" c={result.clusterCheck.startsWith("accepted") ? "green" : result.clusterCheck.startsWith("refused") ? "red" : "dimmed"}>
                  {result.clusterCheck.startsWith("accepted") ? "✓ " : result.clusterCheck.startsWith("refused") ? "✕ " : ""}{result.clusterCheck[0].toUpperCase() + result.clusterCheck.slice(1)}
                </Text>
              )}
              <OutputsTable outputs={result.outputs} />
              <YamlEditor value={result.manifests || result.helmValues || ""} readOnly height="420px" />
            </>
          )}
        </Stack>
    </Stack>
  );
});

/** One row of the field list: label, kind, Required; click to open its editor below. */
function FieldRow({ field: f, index, count, open, unused, templateVersion, onToggle, onMove, children }: {
  field: Field; index: number; count: number; open: boolean; unused: boolean; templateVersion: number;
  onToggle: () => void; onMove: (delta: number) => void; children: ReactNode;
}) {
  const name = f.label || f.variable;
  return (
    <div style={{ borderTop: index ? "1px solid var(--mantine-color-default-border)" : undefined }}>
      <Group justify="space-between" wrap="nowrap" px="md" py={8}>
        <UnstyledButton onClick={onToggle} aria-expanded={open} style={{ flex: 1, minWidth: 0 }}>
          <Group gap="xs" wrap="nowrap">
            <Text size="sm" fw={open ? 600 : 500} truncate>{name}</Text>
            <Text size="xs" c="dimmed" ff="monospace">{f.kind}</Text>
            {f.required && <Badge size="xs" variant="light">Required</Badge>}
            {f.showIf && <Badge size="xs" variant="light" color="gray">conditional</Badge>}
            {unused && <Badge size="xs" variant="light" color="orange">not in template v{templateVersion}</Badge>}
          </Group>
        </UnstyledButton>
        <Group gap={2} wrap="nowrap">
          <ActionIcon variant="subtle" size="sm" disabled={index === 0} onClick={() => onMove(-1)} aria-label={`Move ${name} up`}>↑</ActionIcon>
          <ActionIcon variant="subtle" size="sm" disabled={index === count - 1} onClick={() => onMove(1)} aria-label={`Move ${name} down`}>↓</ActionIcon>
        </Group>
      </Group>
      {open && <Box px="md" pb="md"><Text size="xs" c="dimmed" ff="monospace" mb="xs">var.{f.variable}</Text>{children}</Box>}
    </div>
  );
}
