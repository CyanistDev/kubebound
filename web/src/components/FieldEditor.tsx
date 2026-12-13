import { ActionIcon, Anchor, Button, Checkbox, Collapse, Group, MultiSelect, NumberInput, Select, SimpleGrid, Stack, Switch, Text, TextInput, Textarea } from "@mantine/core";
import { useState } from "react";
import { CHOICE_KINDS, LIST_KINDS, SHOWN_KINDS, type Field, type FieldKind, type Option } from "../types";
import { withHelp } from "./Help";

// Editor for the open field in the form creator: the common settings first,
// the rarer ones (condition, section, sensitive, app page) under "More".

const kindOptions = [
  { group: "Shown to the user", items: [
    { value: "text", label: "Text" }, { value: "textarea", label: "Textarea" }, { value: "number", label: "Number" },
    { value: "toggle", label: "Toggle (on/off)" }, { value: "dropdown", label: "Dropdown" }, { value: "radio", label: "Radio (one choice)" },
    { value: "checkboxes", label: "Checkboxes (several)" }, { value: "multiselect", label: "Multi-select (several)" },
  ] },
  { group: "Hidden", items: [
    { value: "fixed", label: "Fixed value" }, { value: "random", label: "Random value" }, { value: "unset", label: "Not set" },
  ] },
];

const builtinCharsets = ["lower-alnum", "alnum", "hex", "digits", "password", "base64url"];

interface Props {
  field: Field;
  charsets: string[];
  onChange: (field: Field) => void;
  onRemove: () => void;
}

export function FieldEditor({ field: f, charsets, onChange, onRemove }: Props) {
  const [more, setMore] = useState(!!(f.showIf || f.group || f.sensitive || f.showAfterDeploy));
  const set = (patch: Partial<Field>) => onChange({ ...f, ...patch });
  const shown = SHOWN_KINDS.includes(f.kind);
  const isChoice = CHOICE_KINDS.includes(f.kind);

  function changeKind(kind: FieldKind) {
    const patch: Partial<Field> = { kind, default: undefined };
    if (kind === "random" && !f.random) patch.random = { length: 8 };
    if (CHOICE_KINDS.includes(kind) && !f.options?.length) patch.options = [{ label: "", value: "" }];
    set(patch);
  }

  return (
    <Stack gap="sm">
        <SimpleGrid cols={{ base: 1, sm: 2 }}>
          <Select label={withHelp("Kind", "fieldKind")} data={kindOptions} value={f.kind} onChange={(v) => v && changeKind(v as FieldKind)} allowDeselect={false} />
          <TextInput label="Display name" description={shown ? "what the user sees" : "label on the app page"} value={f.label ?? ""} onChange={(e) => set({ label: e.currentTarget.value })} />
        </SimpleGrid>

        {shown && (
          <>
            <TextInput label="Help text" value={f.help ?? ""} onChange={(e) => set({ help: e.currentTarget.value || undefined })} />
            <Checkbox label="Required" checked={!!f.required} onChange={(e) => set({ required: e.currentTarget.checked })} />
          </>
        )}

        {isChoice && <OptionsEditor options={f.options ?? []} onChange={(options) => set({ options })} />}
        {shown && <DefaultEditor field={f} onChange={(d) => set({ default: d })} />}

        {(f.kind === "text" || f.kind === "textarea") && (
          <SimpleGrid cols={{ base: 1, sm: 2 }}>
            <TextInput label={withHelp("Pattern (regex)", "pattern")} placeholder="default: letters, digits, space, . _ @ : / -" value={f.pattern ?? ""} onChange={(e) => set({ pattern: e.currentTarget.value || undefined })} />
            <TextInput label="Message when the pattern does not match" value={f.patternHelp ?? ""} onChange={(e) => set({ patternHelp: e.currentTarget.value || undefined })} />
          </SimpleGrid>
        )}
        {f.kind === "number" && (
          <SimpleGrid cols={2}>
            <NumberInput hideControls label="Min" value={f.min ?? ""} onChange={(v) => set({ min: v === "" ? undefined : Number(v) })} />
            <NumberInput hideControls label="Max" value={f.max ?? ""} onChange={(v) => set({ max: v === "" ? undefined : Number(v) })} />
          </SimpleGrid>
        )}
        {f.kind === "fixed" && (
          <Textarea label={withHelp("Value", "fixedValue")} description="may be a multi-line YAML snippet" autosize minRows={1} value={f.value === undefined ? "" : String(f.value)} onChange={(e) => set({ value: e.currentTarget.value })} />
        )}

        {f.kind === "random" && (
          <SimpleGrid cols={{ base: 1, sm: 3 }}>
            <Select label={withHelp("Characters", "charset")} data={[...builtinCharsets, ...charsets, "custom"]} value={f.random?.chars !== undefined ? "custom" : f.random?.charset ?? "lower-alnum"}
              onChange={(v) => set({ random: { ...f.random!, charset: v === "custom" ? undefined : v ?? undefined, chars: v === "custom" ? f.random?.chars ?? "abc123" : undefined } })} allowDeselect={false} />
            {f.random?.chars !== undefined && <TextInput label="Custom characters" value={f.random.chars} onChange={(e) => set({ random: { ...f.random!, chars: e.currentTarget.value } })} />}
            <NumberInput hideControls label="Length" min={1} max={256} value={f.random?.length ?? 8} onChange={(v) => set({ random: { ...f.random!, length: Number(v) || 1 } })} />
            <TextInput label="Prefix" value={f.random?.prefix ?? ""} onChange={(e) => set({ random: { ...f.random!, prefix: e.currentTarget.value || undefined } })} />
            <TextInput label="Suffix" value={f.random?.suffix ?? ""} onChange={(e) => set({ random: { ...f.random!, suffix: e.currentTarget.value || undefined } })} />
            <Select label={withHelp("Must be a free name", "freeName")} data={[{ value: "none", label: "no check" }, { value: "namespace", label: "namespace" }]} value={f.random?.unique ?? "none"}
              onChange={(v) => set({ random: { ...f.random!, unique: v && v !== "none" ? v : undefined } })} allowDeselect={false} />
          </SimpleGrid>
        )}

        <Anchor component="button" type="button" size="sm" onClick={() => setMore(!more)} aria-expanded={more} w="fit-content">
          {more ? "Fewer settings" : "More settings"}
        </Anchor>
        <Collapse in={more}>
          <Stack gap="sm">
            {shown && (
              <>
                <TextInput label={withHelp("Show only if", "showIf")} description='condition on fields above, e.g. var.public or var.gpu != ""' value={f.showIf ?? ""} onChange={(e) => set({ showIf: e.currentTarget.value || undefined })} />
                <TextInput label={withHelp("Section", "section")} description="fields with the same section are grouped" value={f.group ?? ""} onChange={(e) => set({ group: e.currentTarget.value || undefined })} />
              </>
            )}
            <Switch label={withHelp("Show on the app page after deploy", "showAfterDeploy")} checked={!!f.showAfterDeploy} onChange={(e) => set({ showAfterDeploy: e.currentTarget.checked })} />
            <Switch label={withHelp("Sensitive (masked)", "sensitive")} checked={!!f.sensitive} onChange={(e) => set({ sensitive: e.currentTarget.checked })} />
          </Stack>
        </Collapse>
        <Button size="compact-sm" variant="subtle" color="red" w="fit-content" onClick={onRemove}>Remove field</Button>
    </Stack>
  );
}

function OptionsEditor({ options, onChange }: { options: Option[]; onChange: (o: Option[]) => void }) {
  const update = (i: number, patch: Partial<Option>) => onChange(options.map((o, j) => (j === i ? { ...o, ...patch } : o)));
  return (
    <Stack gap={6}>
      <Text size="sm" fw={500}>Options — display name → value written into the YAML (value may be empty or a YAML snippet)</Text>
      {options.map((o, i) => (
        <Group key={i} gap="xs" wrap="nowrap" align="flex-start">
          <TextInput placeholder="Display name" value={o.label} onChange={(e) => update(i, { label: e.currentTarget.value })} style={{ flex: 1 }} />
          <Textarea placeholder="Value (empty allowed)" autosize minRows={1} value={o.value} onChange={(e) => update(i, { value: e.currentTarget.value })} style={{ flex: 1 }} styles={{ input: { fontFamily: "monospace" } }} />
          <ActionIcon variant="subtle" color="red" mt={6} onClick={() => onChange(options.filter((_, j) => j !== i))} aria-label="Remove option">✕</ActionIcon>
        </Group>
      ))}
      <Button size="compact-sm" variant="light" w="fit-content" onClick={() => onChange([...options, { label: "", value: "" }])}>Add option</Button>
    </Stack>
  );
}

function DefaultEditor({ field: f, onChange }: { field: Field; onChange: (v: unknown) => void }) {
  const options = (f.options ?? []).map((o, i) => ({ value: String(i), label: o.label || `(option ${i + 1})` }));
  const keyOf = (v: unknown) => { const i = (f.options ?? []).findIndex((o) => o.value === v); return i >= 0 ? String(i) : null; };

  if (LIST_KINDS.includes(f.kind)) {
    const keys = Array.isArray(f.default) ? f.default.map(keyOf).filter((k): k is string => k !== null) : [];
    return <MultiSelect label="Default" data={options} value={keys} onChange={(ks) => onChange(ks.length ? ks.map((k) => f.options![Number(k)].value) : undefined)} clearable />;
  }
  if (CHOICE_KINDS.includes(f.kind)) {
    return <Select label="Default" data={options} value={keyOf(f.default)} onChange={(k) => onChange(k === null ? undefined : f.options![Number(k)].value)} clearable />;
  }
  if (f.kind === "toggle") {
    return <Checkbox label="On by default" checked={f.default === true} onChange={(e) => onChange(e.currentTarget.checked)} />;
  }
  if (f.kind === "number") {
    return <NumberInput hideControls label="Default" value={(f.default as number) ?? ""} onChange={(v) => onChange(v === "" ? undefined : Number(v))} />;
  }
  return <TextInput label="Default" value={(f.default as string) ?? ""} onChange={(e) => onChange(e.currentTarget.value || undefined)} />;
}
