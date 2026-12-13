import { ActionIcon, Badge, Button, Group, Menu, Modal, Select, Stack, Text, TextInput, Tooltip, UnstyledButton } from "@mantine/core";
import { useEffect, useState } from "react";
import { YamlEditor } from "./common";
import type { ManifestFile } from "../types";

const NAME = /^[a-z0-9][a-z0-9._-]{0,58}\.ya?ml$/;

// Starter content for a new file (optional).
const STARTERS: Record<string, { name: string; content: string }> = {
  blank: { name: "", content: "" },
  deployment: {
    name: "deployment.yaml",
    content: `apiVersion: apps/v1
kind: Deployment
metadata: { name: app }
spec:
  replicas: 1
  selector: { matchLabels: { app: app } }
  template:
    metadata: { labels: { app: app } }
    spec:
      containers:
        - name: app
          image: \${{ var.image }}
          ports: [{ containerPort: 8080 }]
`,
  },
  service: {
    name: "service.yaml",
    content: `apiVersion: v1
kind: Service
metadata: { name: app }
spec:
  selector: { app: app }
  ports: [{ port: 80, targetPort: 8080 }]
`,
  },
  configmap: { name: "configmap.yaml", content: "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: app-config }\ndata:\n  key: ${{ var.value | quote }}\n" },
  secret: { name: "secret.yaml", content: "apiVersion: v1\nkind: Secret\nmetadata: { name: app-secret }\nstringData:\n  password: ${{ var.password | quote }}\n" },
  pvc: {
    name: "pvc.yaml",
    content: "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: { name: app-data }\nspec:\n  accessModes: [ReadWriteOnce]\n  resources: { requests: { storage: ${{ var.diskSize }} } }\n",
  },
};

const SHORT: Record<string, string> = { persistentvolumeclaim: "pvc", horizontalpodautoscaler: "hpa", poddisruptionbudget: "pdb" };

/** Same rules as the server-side example conversion: split at "---", keep if/for blocks whole, name by kind. */
function splitIntoFiles(text: string, taken: string[] = []): ManifestFile[] {
  const parts: string[][] = [[]];
  for (const line of text.split("\n")) {
    if (line.trim() === "---") parts.push([]);
    else parts[parts.length - 1].push(line);
  }
  const fixed: string[][] = [];
  for (const p of parts) {
    while (p.length && /^\s*\$\{\{\s*end\s*\}\}\s*$/.test(p[0]) && fixed.length) fixed[fixed.length - 1].push(p.shift()!);
    fixed.push(p);
  }
  const merged: string[][] = [];
  let buf: string[] = [];
  for (const p of fixed) {
    buf = buf.length ? [...buf, "---", ...p] : [...p];
    const t = buf.join("\n");
    const opens = (t.match(/\$\{\{\s*(if|for)\b/g) ?? []).length;
    const closes = (t.match(/\$\{\{\s*end\s*\}\}/g) ?? []).length;
    if (opens === closes) {
      merged.push(buf);
      buf = [];
    }
  }
  if (buf.length) merged.push(buf);
  const used = new Set(taken.map((n) => n.replace(/\.ya?ml$/, "")));
  const out: ManifestFile[] = [];
  for (const p of merged) {
    const body = p.join("\n").replace(/^\n+|\n+$/g, "");
    if (!body.trim()) continue;
    const kind = body.match(/^\s*kind:\s*([A-Za-z]+)\s*$/m)?.[1]?.toLowerCase();
    const base = kind ? SHORT[kind] ?? kind : "resource";
    let name = base;
    for (let n = 2; used.has(name); n++) name = `${base}-${n}`;
    used.add(name);
    out.push({ name: `${name}.yaml`, content: body + "\n" });
  }
  return out;
}

/** The YAML files of a template: tabs for the files, an editor for the selected one. onOpen gets the name of the
 *  file shown in the editor whenever that changes (the Live check shows the same file). */
export function ManifestFilesEditor({ files, onChange, onOpen }: { files: ManifestFile[]; onChange: (files: ManifestFile[]) => void; onOpen?: (name: string) => void }) {
  const [active, setActive] = useState(0);
  const [dialog, setDialog] = useState<null | { mode: "new" | "rename"; name: string; starter: string }>(null);
  const current = files[Math.min(active, files.length - 1)];
  const index = Math.min(active, files.length - 1);
  const openName = current?.name;
  useEffect(() => {
    if (openName) onOpen?.(openName);
  }, [openName, onOpen]);
  const canSplit = !!current && current.content.split("\n").some((l) => l.trim() === "---");

  const update = (i: number, patch: Partial<ManifestFile>) => onChange(files.map((f, j) => (j === i ? { ...f, ...patch } : f)));
  const nameError = (name: string, except?: number) =>
    !NAME.test(name) ? "lower-case letters, digits, . _ - and ending .yaml" : files.some((f, j) => f.name === name && j !== except) ? "a file with this name exists" : "";

  function submitDialog() {
    if (!dialog) return;
    if (dialog.mode === "new") {
      onChange([...files, { name: dialog.name, content: STARTERS[dialog.starter]?.content ?? "" }]);
      setActive(files.length);
    } else {
      update(index, { name: dialog.name });
    }
    setDialog(null);
  }
  function remove() {
    if (files.length === 1) return;
    if (current.content.trim() && !confirm(`Delete ${current.name}?`)) return;
    onChange(files.filter((_, j) => j !== index));
    setActive(Math.max(0, index - 1));
  }
  function move(dir: -1 | 1) {
    const j = index + dir;
    if (j < 0 || j >= files.length) return;
    const next = [...files];
    [next[index], next[j]] = [next[j], next[index]];
    onChange(next);
    setActive(j);
  }
  function split() {
    const others = files.filter((_, j) => j !== index).map((f) => f.name);
    const parts = splitIntoFiles(current.content, others);
    if (parts.length < 2) return;
    onChange([...files.slice(0, index), ...parts, ...files.slice(index + 1)]);
  }
  const error = dialog ? nameError(dialog.name, dialog.mode === "rename" ? index : undefined) : "";

  return (
    <Stack gap="xs">
      <Group gap={6} wrap="wrap">
        {files.map((f, i) => (
          <UnstyledButton key={i} onClick={() => setActive(i)}
            style={{
              padding: "4px 10px", borderRadius: 6, fontFamily: "var(--mantine-font-family-monospace)", fontSize: 13,
              border: "1px solid var(--mantine-color-default-border)",
              background: i === index ? "var(--mantine-primary-color-light)" : "transparent",
              fontWeight: i === index ? 600 : 400,
            }}>
            {f.name}
          </UnstyledButton>
        ))}
        <Button size="compact-sm" variant="subtle" onClick={() => setDialog({ mode: "new", name: "", starter: "blank" })}>+ New file</Button>
      </Group>
      {current && (
        <Group justify="space-between" gap="xs">
          <Group gap={6}>
            <Badge variant="light">{files.length} file{files.length === 1 ? "" : "s"}</Badge>
            <Text size="xs" c="dimmed">rendered in this order and applied together</Text>
          </Group>
          <Group gap={4}>
            {canSplit && (
              <Tooltip label="One file per resource (if/for blocks stay together)">
                <Button size="compact-xs" variant="light" onClick={split}>Split into files</Button>
              </Tooltip>
            )}
            <ActionIcon variant="subtle" aria-label="Move left" disabled={index === 0} onClick={() => move(-1)}>←</ActionIcon>
            <ActionIcon variant="subtle" aria-label="Move right" disabled={index === files.length - 1} onClick={() => move(1)}>→</ActionIcon>
            <Menu position="bottom-end">
              <Menu.Target><Button size="compact-xs" variant="default">File ▾</Button></Menu.Target>
              <Menu.Dropdown>
                <Menu.Item onClick={() => setDialog({ mode: "rename", name: current.name, starter: "blank" })}>Rename</Menu.Item>
                <Menu.Item color="red" disabled={files.length === 1} onClick={remove}>Delete</Menu.Item>
              </Menu.Dropdown>
            </Menu>
          </Group>
        </Group>
      )}
      {current && <YamlEditor key={index + current.name} value={current.content} onChange={(v) => update(index, { content: v })} height="520px" />}

      <Modal opened={!!dialog} onClose={() => setDialog(null)} title={dialog?.mode === "new" ? "New file" : "Rename file"}>
        {dialog && (
          <Stack>
            {dialog.mode === "new" && (
              <Select label="Start with" value={dialog.starter} allowDeselect={false}
                data={[{ value: "blank", label: "Empty file" }, { value: "deployment", label: "Deployment" }, { value: "service", label: "Service" },
                  { value: "configmap", label: "ConfigMap" }, { value: "secret", label: "Secret" }, { value: "pvc", label: "PersistentVolumeClaim" }]}
                onChange={(v) => setDialog({ ...dialog, starter: v ?? "blank", name: dialog.name || STARTERS[v ?? "blank"]?.name || "" })} />
            )}
            <TextInput label="File name" placeholder="deployment.yaml" value={dialog.name} data-autofocus
              error={dialog.name && error} onChange={(e) => setDialog({ ...dialog, name: e.currentTarget.value.trim() })}
              onKeyDown={(e) => e.key === "Enter" && !error && submitDialog()} />
            <Button disabled={!!error} onClick={submitDialog}>{dialog.mode === "new" ? "Add file" : "Rename"}</Button>
          </Stack>
        )}
      </Modal>
    </Stack>
  );
}
