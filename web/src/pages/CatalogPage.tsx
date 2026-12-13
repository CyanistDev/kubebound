import { Badge, Card, Chip, Group, SimpleGrid, Text, TextInput } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { EmptyState, PageTitle, QueryState } from "../components/common";
import { formatDuration } from "../format";
import type { CatalogItem } from "../types";

// The user catalog: one grid, most used first, category chips and search as filters.
// Each card is one link named after the item.
export function CatalogPage() {
  const items = useQuery({ queryKey: ["catalog"], queryFn: () => api.get<CatalogItem[]>("/catalog") });
  const [search, setSearch] = useState("");
  const [category, setCategory] = useState<string>("");

  const all = items.data ?? [];
  const categories = [...new Set(all.map((i) => i.category || "Other"))].sort();
  const q = search.trim().toLowerCase();
  const popular = new Set([...all].filter((i) => i.uses > 0).sort((a, b) => b.uses - a.uses).slice(0, 3).map((i) => i.id));
  const shown = all
    .filter((i) => (!category || (i.category || "Other") === category) &&
      (!q || [i.displayName, i.name, i.description, i.category].some((t) => (t ?? "").toLowerCase().includes(q))))
    .sort((a, b) => b.uses - a.uses || a.displayName.localeCompare(b.displayName));

  return (
    <>
      <PageTitle title="Catalog" description="Pick an item, fill in a short form and get a running app." actions={all.length > 0 && (
        <TextInput placeholder="Search the catalog" aria-label="Search the catalog" w={240} value={search} onChange={(e) => setSearch(e.currentTarget.value)} />
      )} />
      <QueryState isLoading={items.isLoading} error={items.error}>
        {all.length === 0 && (
          <EmptyState icon="🛒" title="Nothing here for you yet">
            Catalog items appear when an admin publishes them and gives you access. Ask your platform team.
          </EmptyState>
        )}
        {categories.length > 1 && (
          <Chip.Group value={category} onChange={(v) => setCategory(v as string)}>
            <Group gap="xs" mb="md" role="group" aria-label="Filter by category">
              <Chip value="" size="sm">All</Chip>
              {categories.map((c) => <Chip key={c} value={c} size="sm">{c}</Chip>)}
            </Group>
          </Chip.Group>
        )}
        {all.length > 0 && shown.length === 0 && (
          <EmptyState title={`Nothing matches “${search}”`}>Try another word or clear the category filter.</EmptyState>
        )}
        <SimpleGrid cols={{ base: 1, sm: 2, lg: 3 }}>
          {shown.map((item) => <ItemCard key={item.id} item={item} popular={popular.has(item.id)} />)}
        </SimpleGrid>
      </QueryState>
    </>
  );
}

function ItemCard({ item, popular }: { item: CatalogItem; popular: boolean }) {
  return (
    <Card component={Link} to={`/catalog/${item.id}`} withBorder padding="lg" className="kb-card-link">
      <Group gap="sm" wrap="nowrap" align="flex-start">
        {item.icon && <Text fz={28} lh={1} aria-hidden>{item.icon}</Text>}
        <div>
          <Text fw={600}>{item.displayName}</Text>
          {item.category && <Text size="xs" c="dimmed">{item.category}</Text>}
        </div>
      </Group>
      <Text size="sm" c="dimmed" mt={6} mih={40}>{item.description || item.name}</Text>
      <Group gap={6} mt="sm">
        {popular && <Badge color="gray" variant="light">Popular · {item.uses} running</Badge>}
        {item.needsApproval === "always" && <Badge color="yellow" variant="light">Needs approval</Badge>}
        {item.needsApproval === "maybe" && <Badge color="yellow" variant="light">May need approval</Badge>}
        {item.ttl?.default && <Badge color="orange" variant="light">Stops after {formatDuration(item.ttl.default)}</Badge>}
      </Group>
    </Card>
  );
}
