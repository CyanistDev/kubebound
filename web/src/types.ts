// Types of the KubeBound REST API (/api/v1). Keep in sync with the Go structs
// in internal/store, internal/catalog and internal/template.

export type FieldKind =
  | "text" | "textarea" | "number" | "toggle"
  | "dropdown" | "radio" | "checkboxes" | "multiselect"
  | "fixed" | "random" | "unset";

export const SHOWN_KINDS: FieldKind[] = ["text", "textarea", "number", "toggle", "dropdown", "radio", "checkboxes", "multiselect"];
export const CHOICE_KINDS: FieldKind[] = ["dropdown", "radio", "checkboxes", "multiselect"];
export const LIST_KINDS: FieldKind[] = ["checkboxes", "multiselect"];

export interface Option { label: string; value: string }

interface RandomSettings {
  charset?: string;
  chars?: string;
  length: number;
  prefix?: string;
  suffix?: string;
  unique?: string;
}

export interface Field {
  variable: string;
  kind: FieldKind;
  label?: string;
  help?: string;
  placeholder?: string;
  group?: string;
  required?: boolean;
  default?: unknown;
  options?: Option[];
  pattern?: string;
  patternHelp?: string;
  min?: number;
  max?: number;
  showIf?: string;
  value?: unknown;
  random?: RandomSettings;
  showAfterDeploy?: boolean;
  sensitive?: boolean;
}

interface Output { label: string; value: string; sensitive?: boolean }
export interface Form { fields: Field[]; outputs?: Output[] }

export interface ManifestFile { name: string; content: string }

export interface TemplateSpec {
  engine: "manifests" | "helm";
  namespace: { name: string; create?: boolean; podSecurity?: string };
  files?: ManifestFile[];
  helm?: { repo: string; chart: string; version: string; values: string; releaseName?: string };
  allowedKinds?: string[];
  allowClusterScoped?: string[];
}

export interface Template {
  id: string;
  name: string;
  displayName: string;
  description: string;
  tags: string[];
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  publishedVersion: number;
  draftVersion: number;
  /** Shipped with KubeBound: cannot be edited or deleted; Clone and Share work. */
  builtin: boolean;
  /** Who made the newest version ("" before 0.0.11 or a deleted user) and when; when it was last published. */
  versionBy: string;
  versionAt: string;
  publishedAt: string | null;
}

interface TemplateVersion {
  templateId: string;
  version: number;
  spec: TemplateSpec;
  publishedAt: string | null;
  createdAt: string;
}

export interface TemplateDetail extends Template {
  versions: TemplateVersion[];
  variables: string[];
  problems?: string;
  catalogItems: { id: string; name: string; apps: number }[];
  grants: Grant[];
}

interface Grant { kind: "user" | "group"; subjectId: string; level: "deploy" | "edit" }

export interface SKUSettings {
  clusters?: string[];
  ttl?: { default?: string; max?: string; onExpiry?: string };
  approval?: { enabled?: boolean; approvers: string[]; when?: string };
  publicUrl?: { service: string; port: number; path?: string };
  icon?: string;
  category?: string;
}

export interface SKU {
  id: string;
  name: string;
  displayName: string;
  description: string;
  templateId: string;
  templateName: string;
  templateVersion: number;
  form: Form;
  settings: SKUSettings;
  published: boolean;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  builtin: boolean;
  createdByName: string;
  publishedAt: string | null;
}

export interface SKUDetail extends SKU {
  variables: string[];
  problems?: string;
  /** A render with the form's defaults fails: publishing is allowed, users keeping the defaults would get an error. */
  warnings?: string;
  grants: Grant[];
}

export interface TTL { default?: string; max?: string; onExpiry?: string }

export interface CatalogItem {
  id: string; name: string; displayName: string; description: string; icon?: string; category?: string; uses: number;
  /** "always", "maybe" (depends on the answers), or absent */
  needsApproval?: "always" | "maybe";
  ttl?: TTL;
}

export interface PublicField extends Omit<Field, "value" | "random" | "showAfterDeploy" | "sensitive"> {
  label: string;
}

export interface CatalogDetail extends CatalogItem { fields: PublicField[]; approvers?: string[] }

export interface RenderedOutput { label: string; value: string; sensitive: boolean }

export interface QuotaLine { resource: string; used: string; limit: string; source: string; over?: boolean }

/** POST /catalog/{id}/check: field errors, or what a deploy would create and count. */
export interface CheckResult {
  ok: boolean;
  fields?: Record<string, string>;
  outputs?: RenderedOutput[];
  needsApproval?: boolean;
  approvers?: string[];
  usage?: Record<string, string>;
  quota?: { exempt: boolean; lines: QuotaLine[] };
  objects?: { kind: string; name: string }[];
  clusterError?: string;
}

export interface PreviewResult {
  namespace: string;
  manifests?: string;
  helmValues?: string;
  outputs: RenderedOutput[];
  objects: number;
  fields?: Record<string, string>;
  problems?: string;
  /** How the item's cluster answered the dry run: "accepted by cluster x", "refused by cluster x" or why it was not asked. */
  clusterCheck?: string;
}

export interface Example {
  name: string;
  displayName: string;
  description: string;
  files: Record<string, string>;
}

export interface User {
  id: string;
  username: string;
  displayName: string;
  email: string;
  source: string;
  groups: string[];
}

export interface Me { user: User; isAdmin: boolean; canAuthor: boolean; canCreateTemplates: boolean; canCreateCatalogItems: boolean; canCreateApiKeys: boolean; backupEnabled: boolean; viaApiKey: boolean; assistant?: boolean }

export interface PublicConfig { productName: string; podSecurity: boolean; loginMethods: { local: boolean; oidc: boolean; ldap: boolean } }

export interface AuditEvent {
  id: number;
  at: string;
  actor: string;
  ip: string;
  action: string;
  object: string;
  result: string;
  detail: string;
}

interface InventoryItem { apiVersion: string; kind: string; namespace?: string; name: string }

export interface App {
  id: string;
  name: string;
  catalogItemId: string;
  catalogItemName: string;
  catalogItemDisplayName: string;
  templateName: string;
  templateVersion: number;
  cluster: string;
  namespace: string;
  createdNamespace: boolean;
  ownerId: string;
  ownerName: string;
  answers: Record<string, unknown>;
  inventory: InventoryItem[];
  state: string;
  message: string;
  createdAt: string;
  updatedAt: string;
  expiresAt?: string | null;
  pinned: boolean;
  disabledAt?: string | null;
  decidedBy?: string;
  decisionComment?: string;
  decidedAt?: string | null;
}

export interface Health {
  state: string;
  workloads: { kind: string; name: string; ready: number; desired: number }[];
  pods: { name: string; phase: string; ready: boolean; restarts: number; reason?: string; containers: string[] }[];
}

/** An app in GET /apps: live health from the background check, owner's display name, approvers of requests. */
export interface AppListItem extends App {
  health?: { state?: string; reason?: string; unknown?: boolean };
  ownerDisplayName?: string;
  approvers?: string[];
}

export interface AppDetail extends App {
  outputs: RenderedOutput[];
  health?: Health;
  problem?: string;
  grants: { kind: "user" | "group"; subjectId: string; level: string }[];
  can: Record<string, boolean>;
  url?: string;
  /** Who can approve this request (PendingApproval only). */
  approvers?: string[];
  ownerDisplayName?: string;
  lifecycle: {
    expiresAt?: string | null;
    onExpiry?: string;
    extendMax?: string;
    pinned: boolean;
    warnings: { policy: string; action: string; due: string }[];
  };
}

export interface KubeEvent { time: string; type: string; reason: string; object: string; message: string }

/** Storage explorer: a persistent volume claim of an app. */
export interface Volume {
  appId: string; appName: string; appState: string; ownerName: string; cluster: string; namespace: string;
  name: string; size: string; storageClass: string; accessModes: string[]; phase: string;
}
export interface FileEntry { name: string; dir: boolean; link?: boolean; size: number; modTime: string; mode: string }
export interface FileListing { path: string; entries: FileEntry[]; runsAs: string; canWrite: boolean }
