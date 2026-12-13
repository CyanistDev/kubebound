import { AppShell, Box, Burger, Button, Divider, Group, NavLink, ScrollArea, Text, Title } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { useQueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link, useLocation } from "react-router-dom";
import { api } from "../api";
import { useConfig } from "../App";
import type { Me } from "../types";
import { AssistantPanel, STORAGE_PREFIX } from "./AssistantPanel";
import { PageErrorBoundary } from "./PageErrorBoundary";

interface NavItem { to: string; label: string; show: boolean }
interface NavSection { title?: string; items: NavItem[] }

export function Layout({ me, children }: { me: Me; children: ReactNode }) {
  const [opened, { toggle, close }] = useDisclosure();
  const [assistantOpened, assistant] = useDisclosure();
  const location = useLocation();
  const queryClient = useQueryClient();
  const config = useConfig();

  // Sections are shown only when the user may open at least one item in them.
  const sections: NavSection[] = [
    { items: [
      { to: "/", label: "Catalog", show: true },
      { to: "/apps", label: me.isAdmin ? "All apps" : "My apps", show: true },
      { to: "/storage", label: "Storage", show: true },
      { to: "/approvals", label: "Approvals", show: true },
    ] },
    { title: "Build", items: [
      { to: "/admin/templates", label: "Templates", show: me.canAuthor },
      { to: "/admin/catalog-items", label: "Catalog items", show: me.canAuthor },
      { to: "/admin/examples", label: "Examples", show: me.isAdmin },
      { to: "/admin/helm-charts", label: "Helm charts", show: me.canAuthor },
      { to: "/admin/charsets", label: "Charsets", show: me.isAdmin },
    ] },
    { title: "People & rules", items: [
      { to: "/admin/users", label: "Users & roles", show: me.isAdmin },
      { to: "/admin/quotas", label: "Quotas", show: me.isAdmin },
      { to: "/admin/lifecycle", label: "Lifecycle", show: me.isAdmin },
    ] },
    { title: "Guides", items: [
      { to: "/docs", label: "Docs", show: true },
      { to: "/api", label: "API", show: me.canCreateApiKeys },
    ] },
    { title: "System", items: [
      { to: "/admin", label: "Overview", show: me.isAdmin },
      { to: "/admin/clusters", label: "Clusters", show: me.isAdmin },
      { to: "/admin/gitops", label: "GitOps", show: me.isAdmin },
      { to: "/admin/settings", label: "Settings", show: me.isAdmin },
      { to: "/admin/audit", label: "Audit log", show: me.isAdmin },
    ] },
  ];

  async function logout() {
    const { redirect } = await api.post<{ redirect: string | null }>("/auth/logout");
    // The assistant chat belongs to the user who signed out.
    Object.keys(sessionStorage).filter((k) => k.startsWith(STORAGE_PREFIX)).forEach((k) => sessionStorage.removeItem(k));
    // After an OIDC login: end the provider session too; the provider sends the browser back to /login.
    if (redirect) {
      window.location.assign(redirect);
      return;
    }
    queryClient.setQueryData(["me"], null);
  }

  const isActive = (to: string) => {
    if (to === "/") return location.pathname === "/" || location.pathname.startsWith("/catalog");
    if (to === "/admin") return location.pathname === "/admin";
    return location.pathname.startsWith(to);
  };

  return (
    <AppShell header={{ height: 60 }} navbar={{ width: 232, breakpoint: "sm", collapsed: { mobile: !opened } }} padding={{ base: 16, sm: 32 }}>
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between" wrap="nowrap">
          <Group gap="sm" wrap="nowrap">
            <Burger opened={opened} onClick={toggle} hiddenFrom="sm" size="sm" aria-label="Menu" />
            <LogoMark />
            <Title order={4}>{config.data?.productName ?? "KubeBound"}</Title>
          </Group>
          <Group gap="sm" wrap="nowrap">
            <Text size="sm" c="dimmed" visibleFrom="xs">
              {me.user.displayName || me.user.username}
              {me.isAdmin ? " · admin" : ""}
            </Text>
            <Button variant="default" size="xs" onClick={logout}>Log out</Button>
          </Group>
        </Group>
      </AppShell.Header>

      {me.assistant && <AssistantPanel key={me.user.id} userId={me.user.id} author={me.canAuthor} opened={assistantOpened} onClose={assistant.close} />}

      <AppShell.Navbar p="xs" component="nav" aria-label="Main menu">
        {/* The assistant is an action, not a page: its own button above the menu, not a menu item. */}
        {me.assistant && (
          <>
            <Button variant="default" radius="md" h={36} style={{ alignSelf: "center" }} aria-expanded={assistantOpened}
              leftSection={<Text span c="var(--mantine-primary-color-filled)" aria-hidden>✦</Text>}
              onClick={() => { close(); assistant.toggle(); }}>
              AI Assistant
            </Button>
            <Divider my="sm" />
          </>
        )}
        <ScrollArea>
          {sections.map((section, i) => {
            const visible = section.items.filter((item) => item.show);
            if (visible.length === 0) return null;
            return (
              <div key={i}>
                {section.title && <Text className="kb-nav-section">{section.title}</Text>}
                {visible.map((item) => (
                  <NavLink key={item.to} component={Link} to={item.to} label={item.label} active={isActive(item.to)} onClick={close} />
                ))}
              </div>
            );
          })}
        </ScrollArea>
      </AppShell.Navbar>

      <AppShell.Main><Box maw={1600} mx="auto" className="kb-content"><PageErrorBoundary key={pageKey(location.pathname)} resetKey={location.pathname}>{children}</PageErrorBoundary></Box></AppShell.Main>
    </AppShell>
  );
}

/** Small product mark (accent square with a "K"); decoration only. */
function LogoMark() {
  return <img src="/logo.png" width={32} height={32} alt="" style={{ display: "block", borderRadius: 7 }} />;
}

// pageKey decides when a page is rebuilt from scratch: on every path change, except inside the docs, where the page
// list and its scroll position stay while you move between doc pages.
function pageKey(path: string): string {
  return path === "/docs" || path.startsWith("/docs/") ? "/docs" : path;
}
