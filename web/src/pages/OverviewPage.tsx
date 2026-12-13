import { Anchor, Badge, Card, Group, List, SimpleGrid, Stack, Text, ThemeIcon, Title } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { PageTitle, QueryState } from "../components/common";
import { explainProblem } from "../explain";
import { formatRelative, personName } from "../format";
import { appStatus } from "../status";
import type { AppListItem } from "../types";

// Admin home (GET /admin/overview): what needs attention now, the setup
// checklist while a fresh install is not ready, and a few counts.

interface Overview {
  counts: { apps: number; users: number; catalogItems: number; templates: number };
  attention: {
    unhealthy: AppListItem[];
    stuck: AppListItem[];
    pending: number;
    expiringSoon: AppListItem[];
    unhealthyTotal: number;
    stuckTotal: number;
    expiringSoonTotal: number;
    clusters: { name: string; ok: boolean; error?: string; checkedAt?: string }[];
  };
  setup: { clusterOk: boolean; hasTemplate: boolean; hasPublishedItem: boolean; nonAdminCanDeploy: boolean; appUrlsSet: boolean };
}

export function OverviewPage() {
  const overview = useQuery({ queryKey: ["overview"], queryFn: () => api.get<Overview>("/admin/overview"), refetchInterval: 30000 });
  const o = overview.data;
  return (
    <>
      <PageTitle title="Overview" description="What needs attention on this installation, and how it is set up." />
      <QueryState isLoading={overview.isLoading} error={overview.error}>
        {o && (
          <Stack gap="lg">
            <SetupChecklist setup={o.setup} />
            <Attention a={o.attention} />
            <SimpleGrid cols={{ base: 2, sm: 4 }}>
              <Count label="Apps" value={o.counts.apps} to="/apps" />
              <Count label="Catalog items" value={o.counts.catalogItems} to="/admin/catalog-items" />
              <Count label="Templates" value={o.counts.templates} to="/admin/templates" />
              <Count label="Users" value={o.counts.users} to="/admin/users" />
            </SimpleGrid>
          </Stack>
        )}
      </QueryState>
    </>
  );
}

/** Steps a fresh install needs; hidden once everything is done. */
function SetupChecklist({ setup }: { setup: Overview["setup"] }) {
  const steps: { done: boolean; text: string; to: string; link: string }[] = [
    { done: setup.clusterOk, text: "A cluster is connected and answers", to: "/admin/clusters", link: "Clusters" },
    { done: setup.hasTemplate, text: "A template exists (start from an example)", to: "/admin/examples", link: "Examples" },
    { done: setup.hasPublishedItem, text: "A catalog item is published", to: "/admin/catalog-items", link: "Catalog items" },
    { done: setup.nonAdminCanDeploy, text: "People other than admins may deploy an item", to: "/admin/catalog-items", link: "Catalog items → Access" },
    { done: setup.appUrlsSet, text: "App URLs are set, so apps can get a public address", to: "/admin/settings", link: "Settings" },
  ];
  const open = steps.filter((s) => !s.done).length;
  if (open === 0) return null;
  return (
    <Card withBorder>
      <Title order={2} size="h4" mb={4}>Set up KubeBound</Title>
      <Text size="sm" c="dimmed" mb="sm">{open} of {steps.length} steps left.</Text>
      <List spacing={6} center>
        {steps.map((s) => (
          <List.Item key={s.text} icon={<ThemeIcon size={20} radius="xl" color={s.done ? "green" : "gray"} variant={s.done ? "filled" : "light"}>{s.done ? "✓" : ""}</ThemeIcon>}>
            <Text size="sm" span td={s.done ? "line-through" : undefined} c={s.done ? "dimmed" : undefined}>{s.text}</Text>
            {!s.done && <> — <Anchor component={Link} to={s.to} size="sm">{s.link}</Anchor></>}
          </List.Item>
        ))}
      </List>
    </Card>
  );
}

function Attention({ a }: { a: Overview["attention"] }) {
  const badClusters = a.clusters.filter((c) => c.checkedAt && !c.ok);
  const rows: ReactNode[] = [
    ...badClusters.map((c) => (
      <Row key={"c" + c.name} badge={<Badge color="red">Cluster not reachable</Badge>}>
        <Anchor component={Link} to="/admin/clusters">{c.name}</Anchor> — {c.error}
      </Row>
    )),
    a.pending > 0 && (
      <Row key="pending" badge={<Badge color="yellow">Waiting for approval</Badge>}>
        <Anchor component={Link} to="/approvals">{a.pending} request{a.pending > 1 ? "s" : ""}</Anchor> {a.pending > 1 ? "wait" : "waits"} for a decision
      </Row>
    ),
    ...a.stuck.map((app) => (
      <Row key={"s" + app.id} badge={<Badge color="red">{appStatus(app).label}</Badge>}>
        <AppLink app={app} /> — {app.message || "the deploy did not finish"}
      </Row>
    )),
    more("stuck", a.stuckTotal - a.stuck.length),
    ...a.unhealthy.map((app) => {
      const s = appStatus(app);
      return (
        <Row key={"u" + app.id} badge={<Badge color={s.color}>{s.label}</Badge>}>
          <AppLink app={app} /> — {s.key === "unknown" ? "its cluster did not answer" : explainProblem(s.reason).title}
        </Row>
      );
    }),
    more("unhealthy", a.unhealthyTotal - a.unhealthy.length),
    ...a.expiringSoon.map((app) => (
      <Row key={"e" + app.id} badge={<Badge color="orange" variant="light">Expires soon</Badge>}>
        <AppLink app={app} /> — {app.expiresAt ? formatRelative(app.expiresAt) : ""}
      </Row>
    )),
    more("expiring", a.expiringSoonTotal - a.expiringSoon.length),
  ].filter(Boolean);
  return (
    <Card withBorder>
      <Title order={2} size="h4" mb="sm">Needs attention</Title>
      {rows.length === 0 ? <Text size="sm" c="dimmed">All good: every app runs, no requests wait, all clusters answer.</Text> : <Stack gap={8}>{rows}</Stack>}
    </Card>
  );
}

/** "+N more" under a list the server cut at 50 apps. */
function more(key: string, hidden: number) {
  return hidden > 0 && (
    <Row key={"more-" + key} badge={null}>
      <Anchor component={Link} to="/apps">+{hidden} more</Anchor> <Text span size="sm" c="dimmed">(see All apps)</Text>
    </Row>
  );
}

function Row({ badge, children }: { badge: ReactNode; children: ReactNode }) {
  return (
    <Group gap="sm" wrap="nowrap" align="flex-start">
      <div style={{ minWidth: 170 }}>{badge}</div>
      <Text size="sm">{children}</Text>
    </Group>
  );
}

function AppLink({ app }: { app: AppListItem }) {
  return (
    <>
      <Anchor component={Link} to={`/apps/${app.id}`}>{app.name}</Anchor>
      <Text span size="sm" c="dimmed" title={app.ownerName}> ({personName(app.ownerDisplayName, app.ownerName)})</Text>
    </>
  );
}

function Count({ label, value, to }: { label: string; value: number; to: string }) {
  return (
    <Card withBorder component={Link} to={to} aria-label={`${label}: ${value}`}>
      <Text size="sm" c="dimmed">{label}</Text>
      <Text fz={28} fw={600}>{value}</Text>
    </Card>
  );
}
