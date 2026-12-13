import { Alert, Divider, Group, Loader, Paper, Select, Stack, Table, Text, Title } from "@mantine/core";
import type { ReactNode } from "react";
import { formatDuration } from "../format";
import type { CatalogDetail, CheckResult } from "../types";
import { withHelp } from "./Help";

// The deploy page's side panel: what the user commits to before pressing
// Deploy — cluster, lifetime, approval, quota use and the objects created.

const resourceNames: Record<string, string> = { cpu: "CPU", memory: "Memory", storage: "Storage", apps: "Apps", "nvidia.com/gpu": "GPU" };
const resourceName = (r: string) => resourceNames[r] ?? r;

interface Props {
  item: CatalogDetail;
  check?: CheckResult;
  checking: boolean;
  clusters: string[];
  cluster: string | null;
  onCluster: (c: string) => void;
}

export function WhatYouGet({ item, check, checking, clusters, cluster, onCluster }: Props) {
  const needsApproval = check?.ok ? check.needsApproval : item.needsApproval === "always";
  const approvers = (check?.ok && check.approvers) || item.approvers || [];
  return (
    <Paper withBorder p="lg" aria-labelledby="what-you-get">
      <Group justify="space-between" mb="sm">
        <Title order={2} size="h4" id="what-you-get">What you get</Title>
        {checking && <Loader size="xs" aria-label="Checking your answers" />}
      </Group>
      <Stack gap="sm">
        <Fact label="Cluster">
          {clusters.length > 1 ? (
            <Select size="xs" aria-label="Cluster" data={clusters} value={cluster} onChange={(v) => v && onCluster(v)} allowDeselect={false} />
          ) : clusters.length === 1 ? clusters[0] : <Text span c="orange" size="sm">none available</Text>}
        </Fact>
        <Fact label={withHelp("Lifetime", "lifetime")}>
          {item.ttl?.default
            ? <>Stops after {formatDuration(item.ttl.default)}{item.ttl.max ? `, can be extended to ${formatDuration(item.ttl.max)}` : ""}{item.ttl.onExpiry === "delete" ? " (then deleted)" : " (then paused)"}</>
            : "Runs until you delete it"}
        </Fact>
        <Fact label={withHelp("Approval", "approval")}>
          {needsApproval
            ? <>Needed{approvers.length ? ` from ${approvers.join(", ")}` : ""}. Nothing is created before that.</>
            : item.needsApproval === "maybe" ? "Not needed with these answers" : "Not needed"}
        </Fact>
        <Divider />
        <QuotaFacts check={check} />
        {check?.ok && check.objects && check.objects.length > 0 && (
          <Fact label={withHelp("Creates", "creates")}>{check.objects.map((o) => `${o.kind} ${o.name}`).join(", ")}</Fact>
        )}
        {check?.ok && check.clusterError && (
          <Alert color="yellow" p="xs">
            <Text size="sm">Can't check against the cluster right now; you can still deploy.</Text>
            <Text size="xs" c="dimmed">{check.clusterError}</Text>
          </Alert>
        )}
        {check && !check.ok && <Text size="sm" c="red">Fix the marked fields to see what you get.</Text>}
      </Stack>
    </Paper>
  );
}

function QuotaFacts({ check }: { check?: CheckResult }) {
  if (!check?.ok || !check.quota) return null;
  if (check.quota.exempt) return <Fact label={withHelp("Quota", "quota")}>Admins have no limits</Fact>;
  const usage = Object.entries(check.usage ?? {}).filter(([r]) => r !== "apps");
  const limited = check.quota.lines.filter((l) => l.limit !== "");
  return (
    <>
      {usage.length > 0 && <Fact label="Uses">{usage.map(([r, v]) => `${resourceName(r)} ${v}`).join(" · ")}</Fact>}
      {limited.some((l) => l.over) && <Text size="sm" c="red">This app would go over your quota, so the deploy will be refused.</Text>}
      {limited.length === 0 ? <Fact label={withHelp("Quota", "quota")}>No limits</Fact> : (
        <div>
          <Text size="xs" c="dimmed" mb={4}>{withHelp("Your quota after this app", "quota")}</Text>
          <Table withRowBorders={false} verticalSpacing={2} fz="sm">
            <Table.Tbody>
              {limited.map((l) => (
                <Table.Tr key={l.resource}>
                  <Table.Td>{resourceName(l.resource)}</Table.Td>
                  <Table.Td ta="right">
                    {l.limit === "0" ? <Text span c="red" size="sm">not allowed</Text>
                      : l.over ? <Text span c="red" size="sm">{l.used} of {l.limit}: over the limit</Text>
                      : `${l.used} of ${l.limit === "unlimited" ? "∞" : l.limit}`}
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </div>
      )}
    </>
  );
}

function Fact({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <div>
      <Text size="xs" c="dimmed">{label}</Text>
      <Text size="sm" component="div">{children}</Text>
    </div>
  );
}
