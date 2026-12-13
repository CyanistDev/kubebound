import { Anchor, Button, Card, Group, SimpleGrid, Text } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import type { Example } from "../types";
import { CloneExampleModal } from "./CloneExampleModal";

type ExampleWithIcon = Example & { catalogItems?: { spec?: { icon?: string; category?: string } }[] };

/** Ready-made examples as cards with "Use this" (clone → published template + SKUs). Admins only. */
export function ExampleGallery() {
  const examples = useQuery({ queryKey: ["examples"], queryFn: () => api.get<ExampleWithIcon[]>("/admin/examples") });
  const [cloning, setCloning] = useState<ExampleWithIcon | null>(null);

  return (
    <>
      <SimpleGrid cols={{ base: 1, sm: 2, lg: 3 }}>
        {examples.data?.map((ex) => (
          <Card key={ex.name} withBorder padding="md">
            <Group gap="sm" wrap="nowrap" align="flex-start">
              <Text fz={26} lh={1}>{ex.catalogItems?.[0]?.spec?.icon ?? "📄"}</Text>
              <div>
                <Text fw={600}>{ex.displayName}</Text>
                <Text size="sm" c="dimmed">{ex.description}</Text>
              </div>
            </Group>
            <Group mt="sm" gap="xs">
              <Button size="compact-sm" onClick={() => setCloning(ex)}>Use this</Button>
              <Anchor component={Link} to="/admin/examples" size="sm">View files</Anchor>
            </Group>
          </Card>
        ))}
      </SimpleGrid>
      {cloning && <CloneExampleModal key={cloning.name} example={cloning} onClose={() => setCloning(null)} />}
    </>
  );
}
