import { Alert, Tabs, Loader, Badge, Button, Checkbox, Code, Grid, Group, List, Modal, Paper, Select, Stack, TagsInput, Text, TextInput, Textarea, Title } from "@mantine/core";
import { TemplateReference } from "../components/TemplateReference";
import { useDisclosure } from "@mantine/hooks";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { memo, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, errorText } from "../api";
import { PageTitle, QueryState, YamlEditor } from "../components/common";
import { useConfig, useMe } from "../App";
import { GrantsEditor } from "../components/GrantsEditor";
import { BuiltinNotice } from "../components/common";
import { ManifestFilesEditor } from "../components/ManifestFilesEditor";
import type { Template, TemplateDetail, TemplateSpec } from "../types";
import { changedFile, type FileCheck, type TemplateCheck } from "../liveCheck";
import { showError } from "../notify";
import { withHelp } from "../components/Help";
import { DESCRIPTION_MAX, KEY_NAME_MAX, NAME_MAX, limitProps } from "../limits";

/** A YAML template always has at least one file to edit (e.g. after switching the engine from Helm). */
function withFiles(spec: TemplateSpec | null): TemplateSpec | null {
  if (!spec || spec.engine !== "manifests" || (spec.files && spec.files.length)) return spec;
  return { ...spec, files: [{ name: "resources.yaml", content: "" }] };
}

export function TemplateEditorPage() {
  const { id } = useParams();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const isAdmin = !!useMe().data?.isAdmin;
  const [check, setCheck] = useState<TemplateCheck | null>(null);
  const [checking, setChecking] = useState(false);
  const [fileChecks, setFileChecks] = useState<Record<string, FileCheck>>({});
  const [sampleTab, setSampleTab] = useState("all");
  const [allStale, setAllStale] = useState(false);
  const lastChecked = useRef<TemplateSpec | null>(null); // the spec of the last check sent
  const lastEdited = useRef<TemplateSpec | null>(null); // the spec before the latest edit
  const seq = useRef(0);
  const latest = useRef<Record<string, number>>({}); // newest check per file ("*" = everything)
  const podSecurity = useConfig().data?.podSecurity !== false; // POD_SECURITY
  const detail = useQuery({ queryKey: ["template", id], queryFn: () => api.get<TemplateDetail>(`/templates/${id}`) });

  const [displayName, setDisplayName] = useState("");
  const [description, setDescription] = useState("");
  const [tags, setTags] = useState<string[]>([]);
  const [deleteOpen, del] = useDisclosure();
  const [spec, setSpec] = useState<TemplateSpec | null>(null);
  const [cloneOpen, clone] = useDisclosure();
  const [cloneName, setCloneName] = useState("");

  // Edit the newest version (the draft, or a copy of the latest published one).
  useEffect(() => {
    if (!detail.data) return;
    setDisplayName(detail.data.displayName);
    setDescription(detail.data.description);
    setTags(detail.data.tags ?? []);
    setSpec(withFiles(detail.data.versions[0]?.spec ?? null));
  }, [detail.data]);

  // Live check: 0.7 s after the last change, validate and render with sample values (nothing is saved). When only
  // one file's text changed, only that file is rendered again and its sample tab comes to the front; anything else
  // (first load, a setting, several files, add/remove/rename) checks everything.
  async function runCheck(s: TemplateSpec, file: string | null) {
    const n = ++seq.current;
    latest.current[file ?? "*"] = n;
    lastChecked.current = s;
    setChecking(true);
    try {
      const res = await api.post<TemplateCheck>("/templates/check", file ? { spec: s, file } : { spec: s });
      const newerFull = (latest.current["*"] ?? 0) > n;
      if (n === seq.current) setCheck((c) => (file ? { ...(c ?? res), problems: res.problems, variables: res.variables } : res));
      if (file && !newerFull && latest.current[file] === n) {
        setFileChecks((m) => ({ ...m, ...Object.fromEntries((res.files ?? []).map((f) => [f.name, f])) }));
        setAllStale(true);
      }
      if (!file && latest.current["*"] === n) {
        setFileChecks((m) => Object.fromEntries((res.files ?? []).map((f) => [f.name, (latest.current[f.name] ?? 0) > n ? m[f.name] ?? f : f])));
        setAllStale(false);
      }
    } catch (e) {
      if (n === seq.current) setCheck({ problems: errorText(e), variables: [], objects: 0 });
    } finally {
      if (n === seq.current) setChecking(false);
    }
  }

  useEffect(() => {
    if (!spec) return;
    const edited = changedFile(lastEdited.current, spec);
    lastEdited.current = spec;
    if (edited) setSampleTab(edited);
    const timer = setTimeout(() => void runCheck(spec, changedFile(lastChecked.current, spec)), 700);
    return () => clearTimeout(timer);
  }, [spec]);

  // The All tab renders the whole template again when it was left behind by single-file checks.
  useEffect(() => {
    if (sampleTab === "all" && allStale && spec) void runCheck(spec, null);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- run when the tab or staleness changes, not per edit
  }, [sampleTab, allStale]);

  async function run(action: () => Promise<unknown>, done: string) {
    try {
      const result = await action();
      if (result && typeof result === "object" && "versions" in result) queryClient.setQueryData(["template", id], result);
      await queryClient.invalidateQueries({ queryKey: ["templates"] });
      notifications.show({ color: "green", message: done });
    } catch (e) {
      showError(e);
    }
  }

  const save = () => run(() => api.put(`/templates/${id}`, { displayName, description, tags, spec }), "Draft saved");
  const publish = () => run(async () => { await api.put(`/templates/${id}`, { displayName, description, tags, spec }); return api.post(`/templates/${id}/publish`); }, "Published");
  async function doDelete() {
    try {
      await api.delete(`/templates/${id}`);
      await queryClient.invalidateQueries();
      notifications.show({ color: "green", message: "Template deleted" });
      navigate("/admin/templates");
    } catch (e) {
      showError(e);
    }
  }
  async function doClone() {
    try {
      const version = detail.data!.versions[0].version;
      const t = await api.post<Template>(`/templates/${id}/clone`, { version, name: cloneName });
      clone.close();
      navigate(`/admin/templates/${t.id}`);
    } catch (e) {
      showError(e);
    }
  }

  // Stable lists for the live check, so typing in a file does not redraw it (only new check results do).
  const namesKey = spec?.engine === "manifests" ? (spec.files ?? []).map((f) => f.name).join("\n") : "";
  const emptyKey = (spec?.files ?? []).filter((f) => f.content.trim() === "").map((f) => f.name).join("\n");
  const fileNames = useMemo(() => (namesKey ? namesKey.split("\n") : []), [namesKey]);
  const emptyFiles = useMemo(() => new Set(emptyKey ? emptyKey.split("\n") : []), [emptyKey]);

  const d = detail.data;
  const newest = d?.versions[0];
  const set = (patch: Partial<TemplateSpec>) => spec && setSpec({ ...spec, ...patch });

  return (
    <QueryState isLoading={detail.isLoading} error={detail.error} page="Template">
      {d && spec && (
        <>
          <PageTitle
            title={`Template: ${d.name}`}
            id={d.id}
            description="Edit the YAML on the left; the right side shows problems, variables and a sample render as you type. Publish to make a version catalog items can use."
            actions={<>
              {!d.builtin && <Button variant="subtle" color="red" onClick={del.open}>Delete</Button>}
              <Button variant="default" onClick={clone.open}>Clone</Button>
              {!d.builtin && <Button variant="default" onClick={save}>Save draft</Button>}
              {!d.builtin && <Button onClick={publish}>Save & publish</Button>}
            </>}
          />
          {d.builtin && <BuiltinNotice />}
          <Group gap="xs" mb="md">
            <Text size="sm">Editing</Text>
            <Badge color={newest?.publishedAt ? "green" : "yellow"}>
              v{newest?.version} {newest?.publishedAt ? "(published — saving creates a new draft)" : "(draft)"}
            </Badge>
            {d.publishedVersion > 0 && <Text size="sm" c="dimmed">latest published: v{d.publishedVersion}</Text>}
          </Group>
          {d.problems && <Alert color="orange" mb="md" title="Problems in the saved version"><pre style={{ whiteSpace: "pre-wrap", margin: 0 }}>{d.problems}</pre></Alert>}

          <Grid>
            <Grid.Col span={{ base: 12, lg: 7 }}>
              <Stack>
                {spec.engine === "manifests" ? (
                  <ManifestFilesEditor files={spec.files ?? []} onChange={(files) => set({ files })} onOpen={setSampleTab} />
                ) : (
                  <>
                    <Group grow>
                      <TextInput label="Chart repository" placeholder="https://… or oci://…" description={<>or <code>uploaded</code> for a chart uploaded under Helm charts</>} value={spec.helm?.repo ?? ""} onChange={(e) => set({ helm: { ...spec.helm!, repo: e.currentTarget.value } })} />
                      <TextInput label="Chart" value={spec.helm?.chart ?? ""} onChange={(e) => set({ helm: { ...spec.helm!, chart: e.currentTarget.value } })} />
                      <TextInput label="Version" value={spec.helm?.version ?? ""} onChange={(e) => set({ helm: { ...spec.helm!, version: e.currentTarget.value } })} />
                      <TextInput label="Release name" placeholder="app" value={spec.helm?.releaseName ?? ""} onChange={(e) => set({ helm: { ...spec.helm!, releaseName: e.currentTarget.value || undefined } })} />
                    </Group>
                    <Text size="sm" fw={500}>Extra values file (layered over the chart's values.yaml)</Text>
                    <YamlEditor value={spec.helm?.values ?? ""} onChange={(v) => set({ helm: { ...spec.helm!, values: v } })} height="480px" />
                  </>
                )}
              </Stack>
            </Grid.Col>
            <Grid.Col span={{ base: 12, lg: 5 }}>
              <Tabs defaultValue="check" keepMounted={false}>
                <Tabs.List mb="sm">
                  <Tabs.Tab value="check">Live check {check?.problems || check?.sampleError || Object.values(fileChecks).some((f) => f.problem) ? <Badge ml={4} color="red" size="xs">!</Badge> : null}</Tabs.Tab>
                  <Tabs.Tab value="reference">Reference</Tabs.Tab>
                  <Tabs.Tab value="settings">Settings</Tabs.Tab>
                  <Tabs.Tab value="access">Access & versions</Tabs.Tab>
                </Tabs.List>
                <Tabs.Panel value="check">
                  <LiveCheck check={check} checking={checking} files={fileNames} empty={emptyFiles}
                    fileChecks={fileChecks} tab={sampleTab} onTab={setSampleTab} allStale={allStale} />
                </Tabs.Panel>
                <Tabs.Panel value="reference"><TemplateReference /></Tabs.Panel>
                <Tabs.Panel value="settings">
                <Paper withBorder p="md">
                  <Stack gap="sm">
                    <TextInput {...limitProps(displayName, NAME_MAX)} label="Display name" value={displayName} onChange={(e) => setDisplayName(e.currentTarget.value)} />
                    <Textarea {...limitProps(description, DESCRIPTION_MAX)} label="Description" autosize minRows={2} value={description} onChange={(e) => setDescription(e.currentTarget.value)} />
                    <TagsInput label="Tags" description="for grouping and filtering" value={tags} onChange={setTags} />
                    <Select label={withHelp("Engine", "engine")} data={[{ value: "manifests", label: "Kubernetes YAML" }, { value: "helm", label: "Helm chart" }]} value={spec.engine}
                      onChange={(v) => setSpec(withFiles({ ...spec, engine: (v as TemplateSpec["engine"]) ?? "manifests", helm: spec.helm ?? { repo: "", chart: "", version: "", values: "" } }))} allowDeselect={false} />
                    <TextInput label={withHelp("Namespace", "namespace")} description="usually ${{ var.namespace }}" value={spec.namespace.name} onChange={(e) => set({ namespace: { ...spec.namespace, name: e.currentTarget.value } })} />
                    <Checkbox label="Create the namespace (and remove it with the app)" checked={!!spec.namespace.create} onChange={(e) => set({ namespace: { ...spec.namespace, create: e.currentTarget.checked } })}
                      description={spec.namespace.create || !podSecurity ? undefined : "Using an existing namespace: admins only (its Pod Security is not managed by KubeBound)"} />
                    {podSecurity && <Select label={withHelp("Pod security", "podSecurity")} allowDeselect={false}
                      description="Kubernetes Pod Security level of the app namespace. Privileged (hostPath, privileged pods, host network) is admins only."
                      value={spec.namespace.podSecurity || "baseline"} onChange={(v) => set({ namespace: { ...spec.namespace, podSecurity: v ?? "baseline" } })}
                      data={[
                        { value: "restricted", label: "Restricted (strictest)" },
                        { value: "baseline", label: "Baseline (default)" },
                        { value: "privileged", label: "Privileged (admins only)", disabled: !isAdmin },
                      ]} />}
                    <TagsInput label={withHelp("Allowed kinds", "allowedKinds")} description="empty = default list" value={spec.allowedKinds ?? []} onChange={(v) => set({ allowedKinds: v })} />
                    <TagsInput label={withHelp("Allowed cluster-scoped kinds", "clusterKinds")} description="e.g. PersistentVolume" value={spec.allowClusterScoped ?? []} onChange={(v) => set({ allowClusterScoped: v })} />
                  </Stack>
                </Paper>
                </Tabs.Panel>
                <Tabs.Panel value="access">
                <Stack>
                <Paper withBorder p="md">
                  <Title order={6} mb="xs">Who else may edit</Title>
                  <GrantsEditor title="Template access" help="The creator and admins can always edit. Add users or groups (e.g. a team) here."
                    levels={[{ value: "edit", label: "edit" }]} initial={d.grants ?? []}
                    save={(grants) => api.put(`/templates/${id}/grants`, { grants })} />
                </Paper>
                <Paper withBorder p="md">
                  <Title order={6} mb="xs">Versions</Title>
                  {d.versions.map((v) => (
                    <Text key={v.version} size="sm">v{v.version} — {v.publishedAt ? `published ${new Date(v.publishedAt).toLocaleString()}` : "draft"}</Text>
                  ))}
                </Paper>
                </Stack>
                </Tabs.Panel>
              </Tabs>
            </Grid.Col>
          </Grid>

          <Modal opened={deleteOpen} onClose={del.close} title={`Delete template ${d.name}?`}>
            {(() => {
              const busy = d.catalogItems.filter((s) => s.apps > 0);
              return busy.length > 0 ? (
                <Alert color="red">Cannot delete: apps are deployed from {busy.map((s) => `${s.name} (${s.apps})`).join(", ")}. Delete those apps first.</Alert>
              ) : (
                <Stack>
                  <Text size="sm">All versions are removed{d.catalogItems.length ? ", together with these catalog items:" : "."}</Text>
                  {d.catalogItems.length > 0 && <List size="sm">{d.catalogItems.map((s) => <List.Item key={s.id}>{s.name}</List.Item>)}</List>}
                  <Button color="red" onClick={doDelete}>Delete</Button>
                </Stack>
              );
            })()}
          </Modal>

          <Modal opened={cloneOpen} onClose={clone.close} title={`Clone v${newest?.version} into a new template`}>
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

/** Right side of the editor: problems (with line numbers), variables and the sample render, one tab per file. */
const LiveCheck = memo(function LiveCheck({ check, checking, files, empty, fileChecks, tab, onTab, allStale }: {
  check: TemplateCheck | null; checking: boolean; files: string[]; empty: Set<string>; fileChecks: Record<string, FileCheck>;
  tab: string; onTab: (tab: string) => void; allStale: boolean;
}) {
  if (!check) return <Text size="sm" c="dimmed">Checking…</Text>;
  const fileProblem = files.some((f) => fileChecks[f]?.problem);
  const warning = fileProblem || (!!check.sampleError && !allStale);
  const objects = files.length ? files.reduce((sum, f) => sum + (fileChecks[f]?.objects ?? 0), 0) : check.objects;
  const current = files.includes(tab) ? tab : "all";
  const one = current === "all" ? null : fileChecks[current];
  return (
    <Stack gap="sm">
      <Group gap="xs">
        {check.problems ? <Badge color="red">problems</Badge> : warning ? <Badge color="orange">renders with warnings</Badge> : <Badge color="green">looks good</Badge>}
        {!check.problems && !warning && <Text size="sm" c="dimmed">{objects} object(s) with sample values</Text>}
        {checking && <Loader size="xs" />}
      </Group>
      {check.problems && <Alert color="red" title="Fix before publishing"><pre style={{ whiteSpace: "pre-wrap", margin: 0, fontSize: 12 }}>{check.problems}</pre></Alert>}
      <div>
        <Text size="sm" fw={600} mb={4}>Variables (set up per catalog item in the form creator)</Text>
        {check.variables.length === 0 ? <Text size="sm" c="dimmed">none</Text> : <Group gap={6}>{check.variables.map((v) => <Code key={v}>var.{v}</Code>)}</Group>}
      </div>
      <div>
        <Text size="sm" fw={600} mb={4}>Sample render <Text span size="xs" c="dimmed">(every variable = an example value)</Text></Text>
        {files.length > 0 && (
          <Tabs value={current} onChange={(v) => v && onTab(v)} variant="outline" mb="xs">
            <Tabs.List aria-label="Sample render files">
              <Tabs.Tab value="all">All</Tabs.Tab>
              {files.map((f) => <Tabs.Tab key={f} value={f} rightSection={<FileStatus check={fileChecks[f]} />}>{f}</Tabs.Tab>)}
            </Tabs.List>
          </Tabs>
        )}
        {current === "all" ? (
          <>
            {check.sampleError && !allStale && <Alert color="orange" title="Sample render" mb="xs"><pre style={{ whiteSpace: "pre-wrap", margin: 0, fontSize: 12 }}>{check.sampleError}</pre></Alert>}
            {allStale ? <Loader size="xs" /> : check.sample ? <YamlEditor value={check.sample} readOnly height="360px" /> : null}
          </>
        ) : !one ? (
          <Loader size="xs" />
        ) : one.problem ? (
          <Stack gap="xs">
            <Alert color="red" title={current}><pre style={{ whiteSpace: "pre-wrap", margin: 0, fontSize: 12 }}>{one.problem}</pre></Alert>
            {one.sample.trim() !== "" && <YamlEditor value={one.sample} readOnly height="360px" />}
          </Stack>
        ) : one.sample.trim() === "" ? (
          <Text size="sm" c="dimmed">{empty.has(current) ? "This file is empty." : <>This file renders to nothing with the sample values, for example when all its lines are inside an <code>if</code> that is false.</>}</Text>
        ) : (
          <YamlEditor value={one.sample} readOnly height="360px" />
        )}
      </div>
    </Stack>
  );
});

/** Green tick: the file renders and passes the checks; red cross: it has a problem; nothing while it is checked. */
function FileStatus({ check }: { check?: FileCheck }) {
  if (!check) return null;
  return check.problem
    ? <Text span c="red" fw={700} size="sm" role="img" aria-label="has a problem">✕</Text>
    : <Text span c="green" fw={700} size="sm" role="img" aria-label="no problems">✓</Text>;
}
