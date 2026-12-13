import { notifications } from "@mantine/notifications";
import { Alert, Button, Grid, Paper, Stack, Text, TextInput } from "@mantine/core";
import { useDebouncedValue } from "@mantine/hooks";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, ApiError, errorText } from "../api";
import { DynamicForm, defaultAnswers, visibleAnswers, type Answers } from "../components/DynamicForm";
import { PageTitle, QueryState } from "../components/common";
import { WhatYouGet } from "../components/WhatYouGet";
import type { App, CatalogDetail, CheckResult } from "../types";
import { KEY_NAME_MAX, limitProps } from "../limits";

// Deploy page: the form on the left, "What you get" on the right. The answers
// are checked half a second after the last change, so there is no Check button.
export function CatalogItemPage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const item = useQuery({ queryKey: ["catalog", id], queryFn: () => api.get<CatalogDetail>(`/catalog/${id}`) });
  const clusters = useQuery({ queryKey: ["catalog", id, "clusters"], queryFn: () => api.get<string[]>(`/catalog/${id}/clusters`) });
  const [answers, setAnswers] = useState<Answers>({});
  const [name, setName] = useState("");
  const [cluster, setCluster] = useState<string | null>(null);
  const [deployErrors, setDeployErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (item.data) setAnswers(defaultAnswers(item.data.fields));
  }, [item.data]);
  useEffect(() => {
    if (clusters.data?.length && !cluster) setCluster(clusters.data[0]);
  }, [clusters.data, cluster]);

  const sent = item.data ? visibleAnswers(item.data.fields, answers) : {};
  const [debounced] = useDebouncedValue(JSON.stringify({ answers: sent, cluster }), 500, { leading: true });
  const check = useQuery({
    queryKey: ["catalog", id, "check", debounced],
    queryFn: () => api.post<CheckResult>(`/catalog/${id}/check`, JSON.parse(debounced)),
    enabled: !!item.data && !!cluster,
    placeholderData: keepPreviousData,
    staleTime: 60000,
  });
  const fieldErrors = { ...(check.data && !check.data.ok ? check.data.fields : {}), ...deployErrors };
  const needsApproval = check.data?.ok ? !!check.data.needsApproval : item.data?.needsApproval === "always";

  async function deploy() {
    if (!item.data) return;
    setBusy(true);
    setMessage("");
    setDeployErrors({});
    try {
      const app = await api.post<App>(`/catalog/${id}/deploy`, { name, cluster, answers: sent });
      if (app.state === "PendingApproval") {
        notifications.show({ color: "blue", message: "Request sent: nothing is created until it is approved." });
      }
      navigate(`/apps/${app.id}`);
    } catch (e) {
      if (e instanceof ApiError && e.fields) setDeployErrors(e.fields);
      setMessage(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <QueryState isLoading={item.isLoading} error={item.error} page="Catalog item">
      {item.data && (
        <>
          <PageTitle title={item.data.displayName} description={item.data.description || "Fill in the form and press Deploy."} />
          <Grid gutter="lg">
            <Grid.Col span={{ base: 12, md: 7 }}>
              <Paper withBorder p="lg">
                <Stack>
                  <TextInput {...limitProps(name, KEY_NAME_MAX)} label="App name" description="Optional. Without a name the app is called after its namespace." value={name}
                    onChange={(e) => setName(e.currentTarget.value)} />
                  {item.data.fields.length === 0 ? <Text c="dimmed">This item has no options to choose.</Text> : (
                    <DynamicForm fields={item.data.fields} values={answers} onChange={(v) => { setAnswers(v); setDeployErrors({}); }} errors={fieldErrors} />
                  )}
                </Stack>
              </Paper>
            </Grid.Col>
            <Grid.Col span={{ base: 12, md: 5 }}>
              <Stack style={{ position: "sticky", top: 76 }}>
                <WhatYouGet item={item.data} check={check.data} checking={check.isFetching} clusters={clusters.data ?? []}
                  cluster={cluster} onCluster={setCluster} />
                <Button size="md" onClick={deploy} loading={busy} disabled={clusters.data?.length === 0 || (check.data && !check.data.ok)}>
                  {needsApproval ? "Request" : "Deploy"}
                </Button>
                {message && <Alert color="red" role="alert">{message}</Alert>}
              </Stack>
            </Grid.Col>
          </Grid>
        </>
      )}
    </QueryState>
  );
}
