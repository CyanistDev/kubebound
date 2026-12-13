import { Alert, Button, Center, Divider, Paper, PasswordInput, SegmentedControl, Stack, Text, TextInput, Title } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useSearchParams } from "react-router-dom";
import { api, errorText } from "../api";
import { useConfig } from "../App";

export function LoginPage() {
  const config = useConfig();
  const queryClient = useQueryClient();
  const [params] = useSearchParams();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState(params.get("error") ?? "");
  const [busy, setBusy] = useState(false);
  const [source, setSource] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api.post("/auth/login", { username, password, source: source ?? (config.data?.loginMethods.ldap ? "ldap" : "local") });
      await queryClient.invalidateQueries({ queryKey: ["me"] });
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  const methods = config.data?.loginMethods;
  return (
    <Center mih="100vh" p="md">
      <Paper withBorder shadow="sm" p="xl" w="100%" maw={380}>
        <Stack>
          <Stack align="center" gap={6} mb="xs">
            <img src="/icon-192.png" width={88} height={88} alt="" style={{ borderRadius: 20 }} />
            <Title order={3}>{config.data?.productName ?? "KubeBound"}</Title>
            <Text size="xs" c="dimmed" tt="uppercase" fw={600} style={{ letterSpacing: 1.2 }}>Admin-guided platform</Text>
          </Stack>
          {error && <Alert color="red">{error}</Alert>}

          {methods?.oidc && (
            <>
              {/* A normal link: the browser leaves for the login provider (password never reaches KubeBound). */}
              <Button component="a" href="/api/v1/auth/oidc/start" size="md">Log in with single sign-on</Button>
              <Divider label={methods?.ldap ? "or with a password" : "or local account"} labelPosition="center" />
            </>
          )}

          <form onSubmit={submit}>
            <Stack>
              {methods?.ldap && (
                <SegmentedControl value={source ?? "ldap"} onChange={setSource}
                  data={[{ value: "ldap", label: "Directory (LDAP)" }, { value: "local", label: "Local account" }]} />
              )}
              <TextInput label="Username" value={username} onChange={(e) => setUsername(e.currentTarget.value)} autoComplete="username" required />
              <PasswordInput label="Password" value={password} onChange={(e) => setPassword(e.currentTarget.value)} autoComplete="current-password" required />
              <Button type="submit" loading={busy} variant={methods?.oidc ? "default" : "filled"}>Log in</Button>
            </Stack>
          </form>
        </Stack>
      </Paper>
    </Center>
  );
}
