import { Accordion, Button, Group, Tabs, Text } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../api";
import { CloneExampleModal } from "../components/CloneExampleModal";
import { PageTitle, QueryState, YamlEditor } from "../components/common";
import type { Example } from "../types";

// Shipped examples, visible to admins only. Cloning creates a published
// template version plus unpublished SKUs that can be edited freely.
export function ExamplesPage() {
  const examples = useQuery({ queryKey: ["examples"], queryFn: () => api.get<Example[]>("/admin/examples") });
  const [cloning, setCloning] = useState<Example | null>(null);

  return (
    <>
      <PageTitle title="Examples" description="Working examples to read next to the template guide, or to copy as a start." />
      <Text c="dimmed" mb="md">Working examples, only visible to admins. Read them next to the template guide, or clone one to start your own.</Text>
      <QueryState isLoading={examples.isLoading} error={examples.error}>
        <Accordion variant="separated">
          {examples.data?.map((ex) => (
            <Accordion.Item key={ex.name} value={ex.name}>
              <Accordion.Control>
                <Text fw={600}>{ex.displayName}</Text>
                <Text size="sm" c="dimmed">{ex.name}</Text>
              </Accordion.Control>
              <Accordion.Panel>
                <Group justify="flex-end" mb="sm">
                  <Button size="xs" onClick={() => setCloning(ex)}>Use this</Button>
                </Group>
                <Tabs defaultValue="template.yaml">
                  <Tabs.List>
                    {Object.keys(ex.files).sort().reverse().map((f) => <Tabs.Tab key={f} value={f}>{f}</Tabs.Tab>)}
                  </Tabs.List>
                  {Object.entries(ex.files).map(([f, text]) => (
                    <Tabs.Panel key={f} value={f} pt="sm"><YamlEditor value={text} readOnly height="460px" /></Tabs.Panel>
                  ))}
                </Tabs>
              </Accordion.Panel>
            </Accordion.Item>
          ))}
        </Accordion>
      </QueryState>

      {cloning && <CloneExampleModal key={cloning.name} example={cloning} onClose={() => setCloning(null)} />}
    </>
  );
}
