import { Alert, Box, Button, Checkbox, Code, Divider, Group, Paper, PasswordInput, Stack, Switch, Text, TextInput, Title, Tooltip } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { api, errorText } from "../api";
import { showError } from "../notify";
import { QueryState } from "./common";
import { withHelp } from "./Help";

interface OIDCSettings {
  enabled: boolean; issuer: string; clientId: string; hasClientSecret: boolean; scopes: string[];
  usernameClaim: string; groupsClaim: string; requireVerifiedEmail: boolean; providerLogout: boolean; redirectUrl: string;
  postLogoutRedirectUrl: string;
}
interface LDAPSettings {
  enabled: boolean; url: string; bindDn: string; hasBindPassword: boolean; userBase: string; userFilter: string;
  groupBase: string; groupFilter: string; insecureSkipVerify: boolean; caFile: string;
}
interface LoginSettings {
  oidc: OIDCSettings; ldap: LDAPSettings;
  env: { field: string; variable: string }[]; // fields an environment variable sets (read-only here)
  active: { oidc: boolean; ldap: boolean };
  warnings: string[];
}
interface TestResult { ok: boolean; error?: string }

// Locked wraps a field the environment sets: greyed out, and hovering says which variable to change.
function Locked({ envVar, children }: { envVar: string | undefined; children: (disabled: boolean) => ReactNode }) {
  if (!envVar) return <>{children(false)}</>;
  return (
    <Tooltip label={`Set by ${envVar} (environment variable); change it there`} withArrow position="top-start">
      <Box data-env-locked={envVar}>{children(true)}</Box>
    </Tooltip>
  );
}

// System → Settings → Login: OIDC and LDAP. Environment variables win per field; saving applies at once.
export function LoginSettingsCard() {
  const data = useQuery({ queryKey: ["login-settings"], queryFn: () => api.get<LoginSettings>("/admin/login") });
  const [form, setForm] = useState<LoginSettings | null>(null);
  const [clientSecret, setClientSecret] = useState("");
  const [bindPassword, setBindPassword] = useState("");
  const [scopes, setScopes] = useState("");
  const [tests, setTests] = useState<Record<string, TestResult | "busy">>({});
  const queryClient = useQueryClient();
  useEffect(() => {
    if (data.data) { setForm(data.data); setScopes(data.data.oidc.scopes.join(" ")); }
  }, [data.data]);

  if (!form) return <QueryState isLoading={data.isLoading} error={data.error}>{null}</QueryState>;
  const env: Record<string, string> = Object.fromEntries(form.env.map((e) => [e.field, e.variable]));
  const oidc = (patch: Partial<OIDCSettings>) => setForm({ ...form, oidc: { ...form.oidc, ...patch } });
  const ldap = (patch: Partial<LDAPSettings>) => setForm({ ...form, ldap: { ...form.ldap, ...patch } });

  // What save and test send. Secrets: undefined keeps the stored one, "" removes it.
  const body = (secret?: string, password?: string) => ({ // env is not sent: the server ignores those fields anyway
    oidc: { ...form.oidc, scopes: scopes.split(/[\s,]+/).filter(Boolean), clientSecret: secret },
    ldap: { ...form.ldap, bindPassword: password },
  });

  async function save(secret = clientSecret || undefined, password = bindPassword || undefined) {
    try {
      await api.put("/admin/login", body(secret, password));
      setClientSecret("");
      setBindPassword("");
      await queryClient.invalidateQueries({ queryKey: ["login-settings"] });
      await queryClient.invalidateQueries({ queryKey: ["config"] });
      notifications.show({ color: "green", message: "Login settings saved and applied" });
    } catch (e) {
      showError(e, false); // stays until closed: login settings are worth reading
    }
  }

  async function runTest(method: "oidc" | "ldap") {
    setTests({ ...tests, [method]: "busy" });
    let result: TestResult;
    try {
      result = await api.post<TestResult>("/admin/login/test", { method, ...body(clientSecret || undefined, bindPassword || undefined) });
    } catch (e) {
      result = { ok: false, error: errorText(e) };
    }
    setTests((t) => ({ ...t, [method]: result }));
  }

  const testLine = (method: string, okText: string) => {
    const t = tests[method];
    if (!t || t === "busy") return null;
    return t.ok ? <Alert color="green">{okText}</Alert> : <Alert color="red">{t.error}</Alert>;
  };

  return (
    <Paper withBorder p="md" maw={760}>
      <Stack>
        <Text size="sm" c="dimmed">
          Local accounts always work. OIDC (Keycloak, Entra ID, …) and LDAP / Active Directory can be set up here or with
          environment variables; a field set in the environment is greyed out and wins. Saving applies at once; if new settings are
          refused, the current login keeps working.
        </Text>
        {form.warnings.map((w) => <Alert key={w} color="red" title="Insecure LDAP">{w}</Alert>)}

        <Title order={4}>OIDC</Title>
        <Locked envVar={env["oidc.enabled"]}>{(d) =>
          <Switch label="OIDC login" disabled={d} checked={form.oidc.enabled} onChange={(e) => oidc({ enabled: e.currentTarget.checked })} />}
        </Locked>
        {form.oidc.enabled && (
          <>
            <Locked envVar={env["oidc.issuer"]}>{(d) =>
              <TextInput label={withHelp("Issuer URL", "oidcIssuer")} disabled={d} placeholder="https://keycloak.example.com/realms/main" value={form.oidc.issuer} onChange={(e) => oidc({ issuer: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["oidc.clientId"]}>{(d) =>
              <TextInput label="Client ID" disabled={d} placeholder="kubebound" value={form.oidc.clientId} onChange={(e) => oidc({ clientId: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["oidc.clientSecret"]}>{(d) =>
              <PasswordInput label="Client secret" disabled={d} autoComplete="off" value={clientSecret} onChange={(e) => setClientSecret(e.currentTarget.value)}
                description={d ? "Set in the environment." : form.oidc.hasClientSecret ? "A secret is stored. Leave empty to keep it." : "Required."} />}
            </Locked>
            <Locked envVar={env["oidc.scopes"]}>{(d) =>
              <TextInput label="Scopes" disabled={d} description="Separated by spaces." value={scopes} onChange={(e) => setScopes(e.currentTarget.value)} />}
            </Locked>
            <Locked envVar={env["oidc.usernameClaim"]}>{(d) =>
              <TextInput label={withHelp("Username claim", "oidcClaims")} disabled={d} value={form.oidc.usernameClaim} onChange={(e) => oidc({ usernameClaim: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["oidc.groupsClaim"]}>{(d) =>
              <TextInput label="Groups claim" disabled={d} value={form.oidc.groupsClaim} onChange={(e) => oidc({ groupsClaim: e.currentTarget.value })}
                description="Where the ID token lists the user's groups; dots go into nested values. Keycloak groups: groups · realm roles: realm_access.roles · client roles: resource_access.<client>.roles. Group names may contain spaces." />}
            </Locked>
            <Locked envVar={env["oidc.requireVerifiedEmail"]}>{(d) =>
              <Checkbox label="Only accept e-mail addresses the provider has verified" disabled={d} checked={form.oidc.requireVerifiedEmail}
                onChange={(e) => oidc({ requireVerifiedEmail: e.currentTarget.checked })} />}
            </Locked>
            <Locked envVar={env["oidc.providerLogout"]}>{(d) =>
              <Checkbox label={withHelp("Log out at the provider too", "providerLogout")} disabled={d} checked={form.oidc.providerLogout}
                onChange={(e) => oidc({ providerLogout: e.currentTarget.checked })} />}
            </Locked>
            <Text size="sm">Redirect URL to register at the provider: <Code>{form.oidc.redirectUrl}</Code></Text>
            {form.oidc.providerLogout && <Text size="sm">Post-logout redirect URL to register: <Code>{form.oidc.postLogoutRedirectUrl}</Code></Text>}
            {testLine("oidc", "The provider answered: its discovery document was found.")}
            <Group><Button variant="default" loading={tests.oidc === "busy"} onClick={() => void runTest("oidc")}>Test OIDC</Button></Group>
          </>
        )}

        <Divider />
        <Title order={4}>LDAP / Active Directory</Title>
        <Locked envVar={env["ldap.enabled"]}>{(d) =>
          <Switch label="LDAP login" disabled={d} checked={form.ldap.enabled} onChange={(e) => ldap({ enabled: e.currentTarget.checked })} />}
        </Locked>
        {form.ldap.enabled && (
          <>
            <Locked envVar={env["ldap.url"]}>{(d) =>
              <TextInput label="URL" disabled={d} placeholder="ldaps://dc.example.local:636" value={form.ldap.url} onChange={(e) => ldap({ url: e.currentTarget.value })}
                description="ldaps://host:636 or ldap+starttls://host:389. ldap:// (no TLS) also works but sends every password in clear text." />}
            </Locked>
            {form.ldap.url.startsWith("ldap://") && <Alert color="red">ldap:// sends user passwords and the search account&apos;s password over the network in clear text.</Alert>}
            <Locked envVar={env["ldap.bindDn"]}>{(d) =>
              <TextInput label="Bind DN (search account)" disabled={d} placeholder="CN=kb-search,OU=Service,DC=example,DC=local" value={form.ldap.bindDn} onChange={(e) => ldap({ bindDn: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["ldap.bindPassword"]}>{(d) =>
              <PasswordInput label="Bind password" disabled={d} autoComplete="off" value={bindPassword} onChange={(e) => setBindPassword(e.currentTarget.value)}
                description={d ? "Set in the environment." : form.ldap.hasBindPassword ? "A password is stored. Leave empty to keep it." : "Required."} />}
            </Locked>
            <Locked envVar={env["ldap.userBase"]}>{(d) =>
              <TextInput label="User base" disabled={d} placeholder="DC=example,DC=local" value={form.ldap.userBase} onChange={(e) => ldap({ userBase: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["ldap.userFilter"]}>{(d) =>
              <TextInput label={withHelp("User filter", "ldapFilters")} disabled={d} description="%s = the username." value={form.ldap.userFilter} onChange={(e) => ldap({ userFilter: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["ldap.groupBase"]}>{(d) =>
              <TextInput label="Group base" disabled={d} description="Empty = use the user's memberOf attribute." value={form.ldap.groupBase} onChange={(e) => ldap({ groupBase: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["ldap.groupFilter"]}>{(d) =>
              <TextInput label="Group filter" disabled={d} description="%s = the user's DN. Default (member=%s)." value={form.ldap.groupFilter} onChange={(e) => ldap({ groupFilter: e.currentTarget.value })} />}
            </Locked>
            <Locked envVar={env["ldap.insecureSkipVerify"]}>{(d) =>
              <Checkbox color="red" label="Do not verify the server certificate (insecure)" disabled={d} checked={form.ldap.insecureSkipVerify}
                onChange={(e) => ldap({ insecureSkipVerify: e.currentTarget.checked })} />}
            </Locked>
            <Text size="sm" c="dimmed">Extra CA: {form.ldap.caFile ? <Code>{form.ldap.caFile}</Code> : "none"} (LDAP_CA_FILE or EXTRA_CA_DIR, environment only).</Text>
            {testLine("ldap", "Connected, and the search account could bind.")}
            <Group><Button variant="default" loading={tests.ldap === "busy"} onClick={() => void runTest("ldap")}>Test LDAP</Button></Group>
          </>
        )}

        <Divider />
        <Group>
          <Button onClick={() => void save()}>Save and apply</Button>
          {form.oidc.hasClientSecret && !env["oidc.clientSecret"] && <Button variant="subtle" color="red" onClick={() => void save("", undefined)}>Remove client secret</Button>}
          {form.ldap.hasBindPassword && !env["ldap.bindPassword"] && <Button variant="subtle" color="red" onClick={() => void save(undefined, "")}>Remove bind password</Button>}
        </Group>
      </Stack>
    </Paper>
  );
}
