// Texts behind the ⓘ icons (components/Help.tsx), in one place so they stay consistent with the guide.
// Format: one line = one point; a leading "Label:" is shown in bold. A first line without a label is an intro.
// Keep each text to what the field means and what it changes; the guide has the full story.

export const HELP = {
  // ---- Deploy page (users) ----
  lifetime:
    "How long the app lives before it is switched off.\nExtend: the app page offers it in the last three days, up to the item's maximum.\nAfter expiry: the app is disabled (kept, scaled to zero) or deleted, as the item says.",
  approval:
    "Some items need a yes before anything is created.\nRequest: your answers wait under Approvals until an approver decides.\nThen: the app is deployed as you, counted in your quota.",
  quota:
    "Your limits in total over all your apps: CPU, memory, GPUs, storage and number of apps.\nUses: what this app adds.\nYour quota after this app: your total with it, against each limit. Over a limit, the deploy is refused.",
  creates: "The Kubernetes objects this app makes, in its own namespace. Nothing outside it is touched.",

  // ---- Template editor ----
  engine:
    "YAML: your own manifest files with ${{ }} placeholders.\nHelm: a chart from a repository or the stored charts, plus a values file with placeholders.",
  namespace:
    "Where the app's objects go. Usually ${{ var.namespace }} with a Random field, so every app gets its own.\nCreate: KubeBound creates the namespace and removes it with the app.\nOff: an existing namespace (admins only).",
  podSecurity:
    "The Kubernetes Pod Security level set on the app's namespace.\nbaseline: normal apps; no privileged pods, hostPath or host network.\nrestricted: also non-root only, no extra capabilities. Best when the images allow it.\nprivileged: anything; admins only.",
  allowedKinds:
    "Object kinds this template may create. Empty = the default list (Deployment, StatefulSet, Service, Ingress, ConfigMap, Secret, PVC, Job, CronJob and similar).\nAnything else is refused before deploy.",
  clusterKinds:
    "Kinds outside a namespace, such as PersistentVolume for hostPath or static NFS. Admins only; empty = none allowed.",

  // ---- Catalog item: fields ----
  fieldKind:
    "Text, Textarea, Number, Toggle, Dropdown, Radio, Checkboxes, Multi-select: the user answers.\nFixed: a value you set; users don't see it.\nRandom: generated once per app and kept on every change.\nUnset: no value; the template must handle it.",
  pattern:
    "A regular expression the answer must match. Empty = letters, digits, space and . _ @ : / -\nPair it with a message that says what is allowed.",
  fixedValue: "Inserted as it is. Several lines are fine for a YAML snippet; place it with | nindent(n).",
  charset:
    "Characters the random value is made of.\nlower-alnum: a-z and 0-9, safe for names.\npassword: letters, digits and symbols.\nAdmin charsets: from System → Charsets.",
  freeName:
    "namespace: draws a new value when a namespace of that name already exists in the cluster. Use it for the app's namespace.",
  showIf:
    "Shows the field only when the condition is true, e.g. var.public or var.gpu != \"\".\nHidden fields send no answer: give them a default or handle the empty value.",
  section: "Fields with the same section name are grouped under one heading in the form.",
  showAfterDeploy: "The value is listed on the app page, e.g. a generated password or user name.",
  sensitive: "Hidden on the app page until revealed; every reveal is logged in the audit log.",

  // ---- Catalog item: settings ----
  templateVersion:
    "The template version this item deploys. After moving to a newer one, configure any new variables.\nExisting apps stay on their version until their owners upgrade.",
  clusters: "Where apps of this item may run. Empty = all clusters. With more than one, users pick one.",
  lifetimeDefault: "New apps expire after this: 12h, 7d, 2w. Empty = never.",
  lifetimeMax: "Owners can extend up to this, counted from the day they extend. Empty = no limit.",
  onExpiry:
    "disable: scales the app to zero and keeps everything; the owner can extend and bring it back.\ndelete: removes the app and its volumes.",
  publicUrl:
    "Makes the app reachable at <namespace>.<apps domain>: name the Service and port your template renders, e.g. web and 8080.\nKubeBound adds the Ingress. The apps domain and TLS are set per cluster.",
  approvers:
    "Who may approve: groups such as ldap:DB-Admins or oidc:leads, or users as user:<username>. Admins always can.",
  approvalWhen:
    "A condition on the answers, e.g. var.gpu != \"\". Empty = every deploy needs approval.\nThe deploy page tells users in advance.",
  whoMayDeploy:
    "Users and groups that see the item in their catalog. Admins always can. More on the item's Access tab.",

  // ---- Admin ----
  quotaAppliesTo:
    "User: their own rule wins.\nGroup: otherwise the most generous rule of their groups.\nEveryone: otherwise the default rule; with none, no limit.",
  quotaValues:
    "Empty: this rule says nothing about it.\n0: forbids the resource.\nunlimited: lifts a limit the default rule sets.",
  policyAction:
    "Disable: scale to zero, keep everything.\nDelete: removes the app, its volumes and its namespace.",
  countedSince: "created: since deploy.\nlast changed: since the last change or upgrade.\ndisabled: since it was switched off.",
  warnBefore: "Days before the action during which the app shows a Scheduled clean-up notice with date and reason.",
  policyScope: "Only apps that match every filled field. All empty = all apps. Use Preview before switching it on.",
  roles:
    "Template creator: templates.\nCatalog item creator: catalog items on published templates.\nAPI user: API keys with their own rights.\nFull admin: everything, no quota limits.",
  giveTo:
    "Known group: someone already logged in with it.\nGroup by name: type it exactly as the provider sends it.\nUser: one person.",
  clusterName: "The short name catalog items and apps refer to, e.g. gpu-cluster. Pick it with care.",
  ingress:
    "For public URLs of apps on this cluster.\nDomain: apps get <namespace>.<domain>.\nIngress class: e.g. nginx.\nTLS: none, the controller's default certificate, or a cert-manager ClusterIssuer.",
  keepVolumes: "Volumes users chose to keep are removed this many days after the app was deleted. 0 = keep forever.",
  maxApps: "Apps a non-admin user may have at once (kept-volume apps not counted). 0 = unlimited.",
  apiKeyReadOnly: "The key can only read (GET). Without it, the key can do everything you can.",
  gitopsSync: "Templates and catalog items are read from the folder and updated when something changed. 0 = only on Sync now.",
  oidcIssuer: "The provider's address, e.g. https://keycloak.example.com/realms/main. OIDC login is on when it is set.",
  oidcClaims:
    "Username claim: the token field used as the user name (default preferred_username).\nGroups claim: the field with the user's groups; they appear as oidc:<group>.",
  providerLogout:
    "On: logging out of KubeBound also ends the login at the provider, so the next login asks for the password again. With single sign-on this logs the user out of the provider's other apps too.\nOff: only KubeBound's session ends.",
  ldapFilters:
    "%s is replaced safely (escaped).\nUser filter: %s = what the user typed, e.g. (sAMAccountName=%s) for Active Directory.\nGroup filter: %s = the user's DN, e.g. (member=%s). Empty = the user's memberOf.\nGroups: appear as ldap:<name>.",

  // ---- Statuses ----
  appStatus:
    "Running: applied and ready. Starting: pods coming up. Deploying, Deleting: in progress.\nNeeds attention: parts not ready or missing. Failed: applying failed (the app page says why).\nPaused: scaled to zero, data kept. Expired: lifetime ended. Volumes kept: deleted, data kept for a while.\nWaiting for approval: an approver decides first. Rejected: an approver said no.\nStatus unknown: the cluster did not answer.",
  itemStatus:
    "In catalog: people it is shared with can find and deploy it.\nNot published: only creators see it; publish when the form is ready.",
  templateVersions:
    "Published: the version catalog items use; a published version never changes.\nDraft: saved changes not yet published. Publish makes them the next version.",
} as const;

export type HelpKey = keyof typeof HELP;

export type HelpLine = { label?: string; body: string };

/** A label at the start of a help line ("Create:", "0:"), shown in bold. */
const LINE_LABEL = /^([^.:]{1,40}:)\s+(.*)$/s;

/** Splits a help text into an optional intro sentence and its points (see the format note at the top). */
export function helpLines(text: string): { intro?: string; items: HelpLine[] } {
  const lines = text.split("\n").map((l) => l.trim()).filter(Boolean);
  const parse = (l: string): HelpLine => {
    const m = l.match(LINE_LABEL);
    return m ? { label: m[1], body: m[2] } : { body: l };
  };
  if (lines.length > 1 && !LINE_LABEL.test(lines[0])) return { intro: lines[0], items: lines.slice(1).map(parse) };
  return { items: lines.map(parse) };
}
