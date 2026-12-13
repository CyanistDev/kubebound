import { Center, Loader } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense } from "react";
import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { api, ApiError } from "./api";
import type { Me, PublicConfig } from "./types";
import { Layout } from "./components/Layout";
import { LoginPage } from "./pages/LoginPage";
import { loadPage } from "./staleBuild";

// Every page but Login is its own chunk, loaded on first visit: the first screen no longer waits for the
// YAML editor, the docs renderer and every admin page.
const CatalogPage = lazy(() => loadPage(() => import("./pages/CatalogPage").then((m) => ({ default: m.CatalogPage }))));
const CatalogItemPage = lazy(() => loadPage(() => import("./pages/CatalogItemPage").then((m) => ({ default: m.CatalogItemPage }))));
const TemplatesPage = lazy(() => loadPage(() => import("./pages/TemplatesPage").then((m) => ({ default: m.TemplatesPage }))));
const TemplateEditorPage = lazy(() => loadPage(() => import("./pages/TemplateEditorPage").then((m) => ({ default: m.TemplateEditorPage }))));
const SkusPage = lazy(() => loadPage(() => import("./pages/SkusPage").then((m) => ({ default: m.SkusPage }))));
const FormCreatorPage = lazy(() => loadPage(() => import("./pages/FormCreatorPage").then((m) => ({ default: m.FormCreatorPage }))));
const ExamplesPage = lazy(() => loadPage(() => import("./pages/ExamplesPage").then((m) => ({ default: m.ExamplesPage }))));
const CharsetsPage = lazy(() => loadPage(() => import("./pages/CharsetsPage").then((m) => ({ default: m.CharsetsPage }))));
const AuditPage = lazy(() => loadPage(() => import("./pages/AuditPage").then((m) => ({ default: m.AuditPage }))));
const DocsPage = lazy(() => loadPage(() => import("./pages/DocsPage").then((m) => ({ default: m.DocsPage }))));
const AppsPage = lazy(() => loadPage(() => import("./pages/AppsPage").then((m) => ({ default: m.AppsPage }))));
const AppPage = lazy(() => loadPage(() => import("./pages/AppPage").then((m) => ({ default: m.AppPage }))));
const ClustersPage = lazy(() => loadPage(() => import("./pages/ClustersPage").then((m) => ({ default: m.ClustersPage }))));
const UsersPage = lazy(() => loadPage(() => import("./pages/UsersPage").then((m) => ({ default: m.UsersPage }))));
const QuotasPage = lazy(() => loadPage(() => import("./pages/QuotasPage").then((m) => ({ default: m.QuotasPage }))));
const LifecyclePage = lazy(() => loadPage(() => import("./pages/LifecyclePage").then((m) => ({ default: m.LifecyclePage }))));
const ApiKeysPage = lazy(() => loadPage(() => import("./pages/ApiKeysPage").then((m) => ({ default: m.ApiKeysPage }))));
const ApprovalsPage = lazy(() => loadPage(() => import("./pages/ApprovalsPage").then((m) => ({ default: m.ApprovalsPage }))));
const GitOpsPage = lazy(() => loadPage(() => import("./pages/GitOpsPage").then((m) => ({ default: m.GitOpsPage }))));
const StoragePage = lazy(() => loadPage(() => import("./pages/StoragePage").then((m) => ({ default: m.StoragePage }))));
const HelmChartsPage = lazy(() => loadPage(() => import("./pages/HelmChartsPage").then((m) => ({ default: m.HelmChartsPage }))));
const SettingsPage = lazy(() => loadPage(() => import("./pages/SettingsPage").then((m) => ({ default: m.SettingsPage }))));
const OverviewPage = lazy(() => loadPage(() => import("./pages/OverviewPage").then((m) => ({ default: m.OverviewPage }))));

export function useConfig() {
  return useQuery({ queryKey: ["config"], queryFn: () => api.get<PublicConfig>("/config") });
}

export function useMe() {
  return useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      try {
        return await api.get<Me>("/auth/me");
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null;
        throw e;
      }
    },
  });
}

export function App() {
  const me = useMe();
  const location = useLocation();

  if (me.isLoading) {
    return <Center h="100vh"><Loader /></Center>;
  }
  if (!me.data) {
    return (
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="*" element={<Navigate to="/login" state={{ from: location.pathname }} replace />} />
      </Routes>
    );
  }

  const { canAuthor, isAdmin } = me.data;
  // Right after login: back to the page that asked for it, else admins to Overview, others to the catalog.
  const from = (location.state as { from?: string } | null)?.from;
  const landing = from && from !== "/" && from !== "/login" ? from : isAdmin ? "/admin" : "/";
  return (
    <Layout me={me.data}>
      <Suspense fallback={<Center py="xl"><Loader /></Center>}>
      <Routes>
        <Route path="/login" element={<Navigate to={landing} replace />} />
        <Route path="/" element={<CatalogPage />} />
        <Route path="/catalog/:id" element={<CatalogItemPage />} />
        <Route path="/apps" element={<AppsPage />} />
        <Route path="/apps/:id" element={<AppPage />} />
        <Route path="/storage" element={<StoragePage />} />
        <Route path="/storage/:appId/:volume" element={<StoragePage />} />
        <Route path="/approvals" element={<ApprovalsPage />} />
        {me.data.canCreateApiKeys && <Route path="/api" element={<ApiKeysPage />} />}
        {canAuthor && <Route path="/admin/templates" element={<TemplatesPage />} />}
        {canAuthor && <Route path="/admin/templates/:id" element={<TemplateEditorPage />} />}
        {canAuthor && <Route path="/admin/catalog-items" element={<SkusPage />} />}
        {canAuthor && <Route path="/admin/catalog-items/:id" element={<FormCreatorPage />} />}
        <Route path="/docs" element={<DocsPage />} />
        <Route path="/docs/:slug" element={<DocsPage />} />
        {canAuthor && <Route path="/admin/helm-charts" element={<HelmChartsPage />} />}
        {isAdmin && <Route path="/admin" element={<OverviewPage />} />}
        {isAdmin && <Route path="/admin/examples" element={<ExamplesPage />} />}
        {isAdmin && <Route path="/admin/users" element={<UsersPage />} />}
        {isAdmin && <Route path="/admin/quotas" element={<QuotasPage />} />}
        {isAdmin && <Route path="/admin/lifecycle" element={<LifecyclePage />} />}
        {isAdmin && <Route path="/admin/gitops" element={<GitOpsPage />} />}
        {isAdmin && <Route path="/admin/settings" element={<SettingsPage />} />}
        {isAdmin && <Route path="/admin/clusters" element={<ClustersPage />} />}
        {isAdmin && <Route path="/admin/charsets" element={<CharsetsPage />} />}
        {isAdmin && <Route path="/admin/audit" element={<AuditPage />} />}
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
      </Suspense>
    </Layout>
  );
}
