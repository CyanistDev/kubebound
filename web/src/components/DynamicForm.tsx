import { Checkbox, Fieldset, Group, MultiSelect, NumberInput, Radio, Select, Stack, Switch, Textarea, TextInput } from "@mantine/core";
import { isVisible } from "../showIf";
import type { PublicField } from "../types";

// Renders a SKU form from its field definitions. The user only ever sees
// option display names; the values sent to the server are the option values.
// Mantine needs non-empty option keys, so options are keyed by their index.

export type Answers = Record<string, unknown>;

interface Props {
  fields: PublicField[];
  values: Answers;
  onChange: (values: Answers) => void;
  errors?: Record<string, string>;
}

/** Initial answers: each field's default. */
export function defaultAnswers(fields: PublicField[]): Answers {
  const answers: Answers = {};
  for (const f of fields) if (f.default !== undefined && f.default !== null) answers[f.variable] = f.default;
  return answers;
}

/** Answers for visible fields only (hidden showIf fields are not sent). */
export function visibleAnswers(fields: PublicField[], values: Answers): Answers {
  const result: Answers = {};
  for (const f of fields) {
    if (isVisible(f.showIf, values) && values[f.variable] !== undefined) result[f.variable] = values[f.variable];
  }
  return result;
}

export function DynamicForm({ fields, values, onChange, errors = {} }: Props) {
  const set = (variable: string, value: unknown) => onChange({ ...values, [variable]: value });

  // Keep the admin's order, grouped into sections by "group".
  const groups: { name: string; fields: PublicField[] }[] = [];
  for (const f of fields) {
    if (!isVisible(f.showIf, values)) continue;
    const name = f.group ?? "";
    let group = groups.find((g) => g.name === name);
    if (!group) groups.push((group = { name, fields: [] }));
    group.fields.push(f);
  }

  return (
    <Stack>
      {groups.map((g) => {
        const inputs = g.fields.map((f) => <FieldInput key={f.variable} field={f} value={values[f.variable]} error={errors[f.variable]} onChange={(v) => set(f.variable, v)} />);
        return g.name ? <Fieldset key={g.name} legend={g.name}><Stack>{inputs}</Stack></Fieldset> : <Stack key="_">{inputs}</Stack>;
      })}
    </Stack>
  );
}

interface FieldProps { field: PublicField; value: unknown; error?: string; onChange: (value: unknown) => void }

function FieldInput({ field: f, value, error, onChange }: FieldProps) {
  const common = { label: f.label, description: f.help, required: f.required, error };
  const options = (f.options ?? []).map((o, i) => ({ value: String(i), label: o.label }));
  const keyOf = (v: unknown) => {
    const i = (f.options ?? []).findIndex((o) => o.value === v);
    return i >= 0 ? String(i) : null;
  };
  const valueOf = (key: string | null) => (key === null ? undefined : f.options?.[Number(key)]?.value);
  const listKeys = Array.isArray(value) ? value.map(keyOf).filter((k): k is string => k !== null) : [];
  const listValues = (keys: string[]) => keys.map((k) => valueOf(k));

  switch (f.kind) {
    case "text":
      return <TextInput {...common} placeholder={f.placeholder} value={(value as string) ?? ""} onChange={(e) => onChange(e.currentTarget.value)} />;
    case "textarea":
      return <Textarea {...common} placeholder={f.placeholder} autosize minRows={3} value={(value as string) ?? ""} onChange={(e) => onChange(e.currentTarget.value)} />;
    case "number":
      return <NumberInput hideControls {...common} min={f.min} max={f.max} allowDecimal={false} value={(value as number) ?? ""} onChange={(v) => onChange(v === "" ? undefined : Number(v))} />;
    case "toggle":
      return <Switch label={f.label} description={f.help} error={error} checked={value === true} onChange={(e) => onChange(e.currentTarget.checked)} />;
    case "dropdown":
      return <Select {...common} data={options} value={keyOf(value)} onChange={(k) => onChange(valueOf(k))} allowDeselect={!f.required} />;
    case "radio":
      return (
        <Radio.Group {...common} value={keyOf(value)} onChange={(k) => onChange(valueOf(k))}>
          <Group mt="xs">{options.map((o) => <Radio key={o.value} value={o.value} label={o.label} />)}</Group>
        </Radio.Group>
      );
    case "checkboxes":
      return (
        <Checkbox.Group {...common} value={listKeys} onChange={(keys) => onChange(listValues(keys))}>
          <Group mt="xs">{options.map((o) => <Checkbox key={o.value} value={o.value} label={o.label} />)}</Group>
        </Checkbox.Group>
      );
    case "multiselect":
      return <MultiSelect {...common} data={options} value={listKeys} onChange={(keys) => onChange(listValues(keys))} />;
    default:
      return null;
  }
}
