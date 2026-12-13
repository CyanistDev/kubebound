import { Anchor, Button, CopyButton, Group, Paper, Stack, Tabs, Text, TextInput, Title } from "@mantine/core";
import { useState } from "react";
import { Link } from "react-router-dom";
import { TEMPLATE_REFERENCE } from "../templateReference";

type Entry = (typeof TEMPLATE_REFERENCE)[number]["entries"][number];

// Quick reference for the ${{ }} language next to the template editor: one sub-tab per section (values, filters,
// if/for …), each line with a Copy button and a plain explanation. A search looks through every section.
// The full guide is /docs/placeholders.
export function TemplateReference() {
  const [query, setQuery] = useState("");
  const [section, setSection] = useState<string | null>(TEMPLATE_REFERENCE[0].tab);
  const q = query.trim().toLowerCase();
  const matches = q
    ? TEMPLATE_REFERENCE.map((g) => ({
        ...g,
        entries: g.entries.filter((e) => e.code.toLowerCase().includes(q) || e.explain.toLowerCase().includes(q) || g.tab.toLowerCase().includes(q)),
      })).filter((g) => g.entries.length > 0)
    : [];

  return (
    <Stack gap="sm">
      <Text size="sm" c="dimmed">
        Everything between <code>{"${{"}</code> and <code>{"}}"}</code> is KubeBound's own language; the rest of the YAML is
        copied as is. Copy a line and paste it into a file. Full guide: <Anchor component={Link} to="/docs/placeholders">Placeholder language</Anchor>.
      </Text>
      <TextInput placeholder="Search all sections, e.g. quote, if, random" aria-label="Search the reference" value={query} onChange={(e) => setQuery(e.currentTarget.value)} />
      {q ? (
        <>
          {matches.length === 0 && <Text size="sm" c="dimmed">Nothing matches “{query}”.</Text>}
          {matches.map((g) => (
            <Stack key={g.tab} gap={6}>
              <Title order={4} size="h6">{g.tab}</Title>
              {g.entries.map((e) => <ReferenceLine key={e.code} entry={e} />)}
            </Stack>
          ))}
        </>
      ) : (
        <Tabs value={section} onChange={setSection} variant="pills" keepMounted={false}>
          <Tabs.List aria-label="Reference sections" mb="sm">
            {TEMPLATE_REFERENCE.map((g) => <Tabs.Tab key={g.tab} value={g.tab}>{g.tab}</Tabs.Tab>)}
          </Tabs.List>
          {TEMPLATE_REFERENCE.map((g) => (
            <Tabs.Panel key={g.tab} value={g.tab}>
              <Stack gap={6}>
                <Text size="xs" c="dimmed">{g.title}</Text>
                {g.entries.map((e) => <ReferenceLine key={e.code} entry={e} />)}
              </Stack>
            </Tabs.Panel>
          ))}
        </Tabs>
      )}
    </Stack>
  );
}

function ReferenceLine({ entry: e }: { entry: Entry }) {
  return (
    <Paper withBorder p="xs" radius="sm">
      <Group justify="space-between" align="flex-start" wrap="nowrap" gap="xs">
        <Text component="pre" ff="monospace" size="xs" m={0} style={{ whiteSpace: "pre-wrap", wordBreak: "break-word", minWidth: 0 }}>{e.code}</Text>
        <CopyButton value={e.code}>
          {({ copied, copy }) => (
            <Button size="compact-xs" variant="subtle" onClick={copy} aria-label={`Copy ${e.code}`} style={{ flexShrink: 0 }}>{copied ? "Copied" : "Copy"}</Button>
          )}
        </CopyButton>
      </Group>
      <Text size="xs" c="dimmed" mt={4}>{e.explain}</Text>
    </Paper>
  );
}
