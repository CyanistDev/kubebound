import { Badge, Button, Code, Group, Modal, Stack, Tabs, Text, Textarea } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { EmptyState, PageTitle, QueryState } from "../components/common";
import { Help } from "../components/Help";
import type { App } from "../types";
import { AppStateBadge } from "../components/AppStatus";
import { formatDate, personName } from "../format";
import { byId, DataTable, type Column } from "../components/DataTable";
import { showError } from "../notify";

interface Item extends App { canDecide: boolean; ownerDisplayName?: string }
interface Approvals { waiting: Item[]; mine: Item[]; canApprove: boolean }

// Requests for catalog items that need approval. Approvers land on "Waiting
// for you"; everyone else only sees their own requests (no empty tab).
export function ApprovalsPage() {
  const data = useQuery({ queryKey: ["approvals"], queryFn: () => api.get<Approvals>("/approvals"), refetchInterval: 15000 });
  const [deciding, setDeciding] = useState<{ item: Item; approve: boolean } | null>(null);
  const waiting = data.data?.waiting ?? [];
  return (
    <>
      <PageTitle title="Approvals" description="Requests for catalog items that need someone's OK before they are deployed." />
      <QueryState isLoading={data.isLoading} error={data.error}>
        {data.data && (
          <Tabs defaultValue={data.data.canApprove ? "waiting" : "mine"} keepMounted={false}>
            <Tabs.List mb="md">
              {data.data.canApprove && (
                <Tabs.Tab value="waiting">Waiting for you {waiting.length > 0 && <Badge ml={6} color="yellow">{waiting.length}</Badge>}</Tabs.Tab>
              )}
              <Tabs.Tab value="mine">Your requests</Tabs.Tab>
            </Tabs.List>
            {data.data.canApprove && (
              <Tabs.Panel value="waiting">
                <RequestTable items={waiting} empty="Nothing waits for your decision." hint="Requests you can approve appear here."
                  onDecide={(item, approve) => setDeciding({ item, approve })} />
              </Tabs.Panel>
            )}
            <Tabs.Panel value="mine">
              <RequestTable items={data.data.mine ?? []} empty="You have no requests." hint="Some catalog items need someone's OK first; when you request one, you can follow it here."
                onDecide={(item, approve) => setDeciding({ item, approve })} />
            </Tabs.Panel>
          </Tabs>
        )}
      </QueryState>
      {deciding && <DecisionModal {...deciding} onClose={() => setDeciding(null)} />}
    </>
  );
}

function RequestTable({ items, empty, hint, onDecide }: { items: Item[]; empty: string; hint: string; onDecide: (i: Item, approve: boolean) => void }) {
  const columns = useMemo(() => approvalColumns(onDecide), [onDecide]);
  if (items.length === 0) return <EmptyState icon="✅" title={empty}>{hint}</EmptyState>;
  return (
    <DataTable id="approvals" columns={columns} rows={items} rowKey={byId} highlight={false} miw={720} />
  );
}

function DecisionModal({ item, approve, onClose }: { item: Item; approve: boolean; onClose: () => void }) {
  const queryClient = useQueryClient();
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  async function decide() {
    setBusy(true);
    try {
      await api.post(`/apps/${item.id}/${approve ? "approve" : "reject"}`, { comment });
      notifications.show({ color: approve ? "green" : "orange", message: approve ? `${item.name} approved; it is being deployed` : `${item.name} rejected` });
      await queryClient.invalidateQueries({ queryKey: ["approvals"] });
      onClose();
    } catch (e) {
      showError(e);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal opened onClose={onClose} title={`${approve ? "Approve" : "Reject"} ${item.name}?`}>
      <Stack>
        <Text size="sm">{approve ? "The app is deployed with these choices, as " + item.ownerName + "." : "The requester sees your comment."}</Text>
        <Textarea label={approve ? "Comment (optional)" : "Why? (required)"} autosize minRows={2} value={comment} onChange={(e) => setComment(e.currentTarget.value)} />
        <Button color={approve ? undefined : "red"} loading={busy} disabled={!approve && !comment.trim()} onClick={decide}>{approve ? "Approve and deploy" : "Reject"}</Button>
      </Stack>
    </Modal>
  );
}

// Columns of the approval list; onDecide opens the approve/reject dialog.
function approvalColumns(onDecide: (app: Item, approve: boolean) => void): Column<Item>[] {
  return [
    { key: "request", name: "Request", sort: (a) => a.name, render: (a) => <><Link to={`/apps/${a.id}`}>{a.name}</Link><Text size="xs" c="dimmed">{formatDate(a.createdAt)}</Text></> },
    { key: "item", name: "Item", sort: (a) => a.catalogItemDisplayName, render: (a) => <>{a.catalogItemDisplayName}<Text size="xs" c="dimmed">{a.cluster}</Text></> },
    { key: "by", name: "By", sort: (a) => personName(a.ownerDisplayName, a.ownerName), render: (a) => <span title={a.ownerName}>{personName(a.ownerDisplayName, a.ownerName)}</span> },
    { key: "choices", name: "Choices", render: (a) => (
      <Stack gap={2}>
        {Object.entries(a.answers ?? {}).map(([k, v]) => <Text key={k} size="xs"><Code>{k}</Code> {typeof v === "string" ? v : JSON.stringify(v)}</Text>)}
      </Stack>
    ) },
    { key: "state", name: "State", sort: (a) => a.state, help: <Help id="appStatus" topic="State" />, render: (a) => <>
      <AppStateBadge app={a} />
      {a.decisionComment && <Text size="xs" c="dimmed">{a.decidedBy}: {a.decisionComment}</Text>}
    </> },
    { key: "actions", name: "", render: (a) => a.canDecide && (
      <Group gap={4} wrap="nowrap">
        <Button size="compact-sm" onClick={() => onDecide(a, true)}>Approve</Button>
        <Button size="compact-sm" variant="light" color="red" onClick={() => onDecide(a, false)}>Reject</Button>
      </Group>
    ) },
  ];
}
