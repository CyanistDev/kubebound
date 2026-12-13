import { Alert, Button, Code, Group, Modal, MultiSelect, SegmentedControl, Select, Stack, Stepper, Switch, Table, Text, TextInput } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, errorText } from "../api";
import type { SKU, Template, TemplateDetail } from "../types";
import { withHelp } from "./Help";
import { PICK_LIMIT } from "./common";
import { DESCRIPTION_MAX, KEY_NAME_MAX, NAME_MAX, limitProps } from "../limits";

type Mode = "ask" | "fixed" | "random" | "unset";
interface VarSetup { variable: string; mode: Mode; label: string; value: string }
interface Directory { users: { id: string; label: string }[]; groups: string[] }

/** First guess for a variable: namespace → random free name, secrets → hidden random, else ask the user. */
function guess(variable: string): VarSetup {
  const v = variable.toLowerCase();
  const label = variable.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/^./, (c) => c.toUpperCase());
  if (v === "namespace") return { variable, mode: "random", label: "Namespace", value: "" };
  if (/(password|token|secret|key)/.test(v)) return { variable, mode: "random", label, value: "" };
  return { variable, mode: "ask", label, value: "" };
}

/** Step-by-step creation of a SKU; the full form creator opens afterwards for fine-tuning. */
export function SkuWizard({ onClose }: { onClose: () => void }) {
  const templates = useQuery({ queryKey: ["templates"], queryFn: () => api.get<Template[]>("/templates") });
  const directory = useQuery({ queryKey: ["directory"], queryFn: () => api.get<Directory>("/directory") });
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [step, setStep] = useState(0);
  const [templateId, setTemplateId] = useState<string | null>(null);
  const [version, setVersion] = useState(0);
  const [name, setName] = useState("");
  const [vars, setVars] = useState<VarSetup[]>([]);
  const [look, setLook] = useState({ displayName: "", description: "", icon: "", category: "" });
  const [who, setWho] = useState<string[]>([]);
  const [publish, setPublish] = useState(true);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const published = (templates.data ?? []).filter((t) => t.publishedVersion > 0);

  // Step 1 → 2: read the variables of the template's published version.
  async function loadVariables() {
    setError("");
    const t = published.find((x) => x.id === templateId);
    if (!t || !/^[a-z][a-z0-9-]{1,62}$/.test(name)) {
      setError("Pick a template and give a name (lowercase letters, digits, -).");
      return;
    }
    try {
      const detail = await api.get<TemplateDetail>(`/templates/${t.id}`);
      const v = detail.versions.find((x) => x.version === t.publishedVersion);
      const check = await api.post<{ variables: string[] }>("/templates/check", { spec: v?.spec });
      setVersion(t.publishedVersion);
      setVars(check.variables.map(guess));
      setLook({ ...look, displayName: look.displayName || t.displayName });
      setStep(1);
    } catch (e) {
      setError(errorText(e));
    }
  }

  const update = (i: number, patch: Partial<VarSetup>) => setVars(vars.map((v, j) => (j === i ? { ...v, ...patch } : v)));

  function field(v: VarSetup) {
    switch (v.mode) {
      case "ask": return { variable: v.variable, kind: "text", label: v.label, default: v.value || undefined, required: !v.value };
      case "fixed": return { variable: v.variable, kind: "fixed", value: v.value };
      case "unset": return { variable: v.variable, kind: "unset" };
      default:
        return v.variable === "namespace"
          ? { variable: v.variable, kind: "random", label: v.label, random: { charset: "lower-alnum", length: 5, prefix: name.slice(0, 20) + "-", unique: "namespace" } }
          : { variable: v.variable, kind: "random", label: v.label, random: { charset: "alnum", length: 24 }, showAfterDeploy: true, sensitive: true };
    }
  }

  async function create() {
    setBusy(true);
    setError("");
    try {
      const sku = await api.post<SKU>("/catalog-items", {
        name, displayName: look.displayName || name, description: look.description, templateId, templateVersion: version,
        form: { fields: vars.map(field) }, settings: { icon: look.icon || undefined, category: look.category || undefined },
      });
      const grants = who.map((w) => (w.startsWith("user:") ? { kind: "user", subjectId: w.slice(5), level: "deploy" } : { kind: "group", subjectId: w, level: "deploy" }));
      if (grants.length) await api.put(`/catalog-items/${sku.id}/grants`, { grants });
      if (publish) {
        try {
          await api.post(`/catalog-items/${sku.id}/publish`);
        } catch (e) {
          notifications.show({ color: "orange", message: `Created, but not published yet: ${errorText(e)}`, autoClose: 12000 });
        }
      }
      await queryClient.invalidateQueries({ queryKey: ["skus"] });
      notifications.show({ color: "green", message: publish ? "Catalog item created and published" : "Catalog item created" });
      onClose();
      navigate(`/admin/catalog-items/${sku.id}`);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  const whoOptions = [
    { group: "Groups", items: (directory.data?.groups ?? []).map((g) => ({ value: g, label: g })) },
    { group: "Users", items: (directory.data?.users ?? []).map((u) => ({ value: "user:" + u.id, label: u.label })) },
  ];

  return (
    <Modal opened onClose={onClose} title="New catalog item" size="xl">
      <Stepper active={step} onStepClick={(s) => s < step && setStep(s)} size="sm">
        <Stepper.Step label="Template">
          <Stack mt="md">
            <Select label="Template" description="only templates with a published version" searchable value={templateId} onChange={setTemplateId}
              data={published.map((t) => ({ value: t.id, label: `${t.displayName} (v${t.publishedVersion})` }))} />
            <TextInput {...limitProps(name, KEY_NAME_MAX)} label="Item name" description="lowercase letters, digits and -; e.g. postgres-small" value={name} onChange={(e) => setName(e.currentTarget.value)} />
          </Stack>
        </Stepper.Step>
        <Stepper.Step label="Fields">
          <Stack mt="md" gap="xs">
            <Text size="sm" c="dimmed">How is each variable filled? <b>Ask</b> shows it in the form; the others are hidden from users.</Text>
            {vars.length === 0 && <Text size="sm">This template has no variables.</Text>}
            <Table>
              <Table.Tbody>
                {vars.map((v, i) => (
                  <Table.Tr key={v.variable}>
                    <Table.Td w={150}><Code>var.{v.variable}</Code></Table.Td>
                    <Table.Td>
                      <SegmentedControl size="xs" value={v.mode} onChange={(m) => update(i, { mode: m as Mode })}
                        data={[{ value: "ask", label: "Ask" }, { value: "fixed", label: "Fixed" }, { value: "random", label: "Random" }, { value: "unset", label: "Unset" }]} />
                    </Table.Td>
                    <Table.Td>
                      {v.mode === "fixed" && <TextInput size="xs" placeholder="value" value={v.value} onChange={(e) => update(i, { value: e.currentTarget.value })} />}
                      {v.mode === "random" && <Text size="xs" c="dimmed">{v.variable === "namespace" ? `${name}-xxxxx, checked to be free` : "24 random characters, shown masked after deploy"}</Text>}
                    </Table.Td>
                  </Table.Tr>
                ))}
              </Table.Tbody>
            </Table>
          </Stack>
        </Stepper.Step>
        <Stepper.Step label="Form">
          <Stack mt="md" gap="xs">
            <Text size="sm" c="dimmed">What users see. A default makes the field optional. Dropdowns, numbers and checks can be refined later in the form creator.</Text>
            {vars.filter((v) => v.mode === "ask").length === 0 && <Text size="sm">No field is shown to users.</Text>}
            {vars.map((v, i) => v.mode === "ask" && (
              <Group key={v.variable} grow>
                <TextInput size="xs" label={`Label for var.${v.variable}`} value={v.label} onChange={(e) => update(i, { label: e.currentTarget.value })} />
                <TextInput size="xs" label="Default" value={v.value} onChange={(e) => update(i, { value: e.currentTarget.value })} />
              </Group>
            ))}
          </Stack>
        </Stepper.Step>
        <Stepper.Step label="Catalog & access">
          <Stack mt="md">
            <Group grow>
              <TextInput {...limitProps(look.displayName, NAME_MAX)} label="Display name" value={look.displayName} onChange={(e) => setLook({ ...look, displayName: e.currentTarget.value })} />
              <TextInput label="Icon" placeholder="🐘" value={look.icon} onChange={(e) => setLook({ ...look, icon: e.currentTarget.value })} />
              <TextInput label="Category" placeholder="Databases" value={look.category} onChange={(e) => setLook({ ...look, category: e.currentTarget.value })} />
            </Group>
            <TextInput {...limitProps(look.description, DESCRIPTION_MAX)} label="Description" value={look.description} onChange={(e) => setLook({ ...look, description: e.currentTarget.value })} />
            <MultiSelect limit={PICK_LIMIT} label={withHelp("Who may deploy it", "whoMayDeploy")} description="users or groups; admins always can" searchable data={whoOptions} value={who} onChange={setWho} />
            <Switch label="Publish to the catalog now" checked={publish} onChange={(e) => setPublish(e.currentTarget.checked)} />
          </Stack>
        </Stepper.Step>
      </Stepper>
      {error && <Alert color="red" mt="md">{error}</Alert>}
      <Group justify="space-between" mt="lg">
        <Button variant="default" onClick={() => (step === 0 ? onClose() : setStep(step - 1))}>{step === 0 ? "Cancel" : "Back"}</Button>
        {step === 0 && <Button onClick={loadVariables}>Next</Button>}
        {step > 0 && step < 3 && <Button onClick={() => setStep(step + 1)}>Next</Button>}
        {step === 3 && <Button loading={busy} onClick={create}>{publish ? "Create and publish" : "Create"}</Button>}
      </Group>
    </Modal>
  );
}
