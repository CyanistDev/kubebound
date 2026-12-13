// Quick reference for the ${{ }} template language, shown in the template editor's Reference tab.
// Every entry is text a user can copy into a template. The full story is docs/guide/build/placeholders.md;
// internal/placeholder/reference_test.go fails when the engine gains a filter, function or built-in value
// that is missing here.

interface ReferenceEntry {
  /** Exactly what to write (copied as is). */
  code: string;
  /** What it does, in one or two short sentences. */
  explain: string;
}

interface ReferenceGroup {
  /** Short sub-tab label. */
  tab: string;
  /** One line shown above the section's entries. */
  title: string;
  entries: ReferenceEntry[];
}

export const TEMPLATE_REFERENCE: ReferenceGroup[] = [
  {
    tab: "Values",
    title: "Variables, optional lines, defaults, comments",
    entries: [
      { code: "${{ var.name }}", explain: "The value of variable name. The catalog item's form decides how it is filled (shown, fixed, random, unset)." },
      { code: "${{ var.name? }}", explain: "Optional line: the whole line disappears when the value is empty or not set." },
      { code: '${{ var.name | default("x") }}', explain: 'Uses "x" when the value is not set.' },
      { code: "${{# note }}", explain: "A comment; removed from the output." },
      { code: "$${{", explain: "A literal ${{ in the output (Helm-style {{ }} and shell ${VAR} need no escaping)." },
    ],
  },
  {
    tab: "Built-in",
    title: "Values KubeBound fills in for every app",
    entries: [
      { code: "${{ app.id }}", explain: "The app's id." },
      { code: "${{ app.name }}", explain: "The app's name." },
      { code: "${{ app.namespace }}", explain: "The namespace the app is deployed into (after rendering)." },
      { code: "${{ app.host }}", explain: "The app's public host name, <namespace>.<apps domain>; empty without an apps domain." },
      { code: "${{ app.url }}", explain: "The app's public address with http(s)://; empty without an apps domain." },
      { code: "${{ user.name }}", explain: "Who deploys the app." },
      { code: "${{ user.email }}", explain: "The deploying user's email." },
      { code: "${{ cluster.name }}", explain: "The target cluster." },
      { code: "${{ cluster.openshift }}", explain: "true on OpenShift, which sets user and group IDs itself." },
      { code: "${{ catalogItem.name }}", explain: "The catalog item the app was deployed from." },
    ],
  },
  {
    tab: "Random",
    title: "Made once per app and kept on every change",
    entries: [
      { code: "${{ random.password(24) }}", explain: "24 letters, digits and - _ . ~ + = @ %. Made once per app and kept on every change." },
      { code: "${{ random.hex(16) }}", explain: "16 characters 0-9 a-f." },
      { code: "${{ random.string(16) }}", explain: "16 characters a-z A-Z 0-9." },
      { code: "${{ random.lower(8) }}", explain: "8 characters a-z 0-9, starting with a letter (good for names)." },
      { code: "${{ random.digits(6) }}", explain: "6 digits." },
      { code: "${{ random.base64url(32) }}", explain: "32 characters a-z A-Z 0-9 - _." },
      { code: '${{ random.charset(12, "name") }}', explain: "12 characters from an admin-defined charset (Build → Charsets)." },
      { code: "${{ random.uuid() }}", explain: "A UUID." },
    ],
  },
  {
    tab: "Filters",
    title: "Change a value; chain them with |",
    entries: [
      { code: "${{ var.name | quote }}", explain: 'Wraps in "…". Use for text that could look like a number, yes/no, or contain a colon.' },
      { code: "${{ var.name | squote }}", explain: "Wraps in '…'." },
      { code: "${{ var.name | lower }}", explain: "Lower case." },
      { code: "${{ var.name | upper }}", explain: "Upper case." },
      { code: "${{ var.name | trim }}", explain: "Removes spaces and line breaks at both ends." },
      { code: "${{ var.name | trunc(20) }}", explain: "Keeps the first 20 characters." },
      { code: '${{ var.name | replace("a", "b") }}', explain: 'Replaces every "a" with "b".' },
      { code: '${{ var.list | join(",") }}', explain: "A list (checkboxes, multi-select) as one text." },
      { code: "${{ var.text | base64 }}", explain: "Base64, for a Secret's data: (or write plain text under stringData:)." },
      { code: "${{ var.text | sha256 }}", explain: "A hash; in a pod annotation it restarts the pods when the value changes." },
      { code: "${{ var.env | nindent(2) }}", explain: "A multi-line value on new lines, indented 2 spaces. Use the column of the keys around it (2 under data:, not more)." },
      { code: "${{ var.env | indent(4) }}", explain: "Indents every line of a multi-line value 4 spaces (no new line first)." },
      { code: "${{ var.list | toYaml }}", explain: "A list or object written as YAML." },
      { code: "${{ var.list | toJson }}", explain: "A list or object written as JSON." },
      { code: '${{ var.name | lower | trunc(20) | quote }}', explain: "Filters run left to right." },
    ],
  },
  {
    tab: "if / for",
    title: "Keep lines only when something is true, or repeat them per list item",
    entries: [
      { code: "${{ if var.public }}\n…\n${{ end }}", explain: "Keeps the lines between when true (on, not empty, not 0). A tag on its own line removes that line." },
      { code: '${{ if var.size == "large" }}\n…\n${{ else if isset(var.zone) }}\n…\n${{ else }}\n…\n${{ end }}', explain: "Several cases. Blocks may wrap whole documents (with ---) but must end in the same file." },
      { code: "${{ for port in var.ports }}\n- containerPort: ${{ port }}\n${{ end }}", explain: "One copy per list item (checkboxes, multi-select). An unset list gives no rows." },
    ],
  },
  {
    tab: "Conditions",
    title: "What can follow if or else if",
    entries: [
      { code: "${{ if not var.public }}", explain: "The opposite." },
      { code: "${{ if isset(var.zone) }}", explain: "The variable has a value (not unset, not empty)." },
      { code: '${{ if var.gpu != "none" }}', explain: "Compare text with == or !=." },
      { code: "${{ if var.replicas > 2 }}", explain: "Compare numbers with <, <=, >, >=." },
      { code: '${{ if var.size in ["large", "xl"] }}', explain: "One of a list." },
      { code: '${{ if "beta" in var.features }}', explain: "A list contains a value." },
      { code: '${{ if var.public and (var.tls or isset(var.host)) }}', explain: "Combine with and, or and brackets." },
    ],
  },
  {
    tab: "Patterns",
    title: "Common combinations to copy whole",
    entries: [
      {
        code: "data:\n  ${{ if isset(var.env) }}\n  ${{ var.env | nindent(2) }}\n  ${{ end }}",
        explain: "Optional KEY: value lines from a textarea under a ConfigMap's data:. nindent(2) matches the 2 spaces of the keys.",
      },
      {
        code: "${{ if not cluster.openshift }}\nrunAsUser: 1000\nfsGroup: 1000\n${{ end }}",
        explain: "Fixed user and group IDs only outside OpenShift (OpenShift assigns its own).",
      },
      {
        code: "annotations:\n  checksum/config: ${{ var.config | sha256 }}",
        explain: "Restarts the pods when the config changes.",
      },
      {
        code: "stringData:\n  PASSWORD: ${{ var.password | quote }}",
        explain: "A generated secret: make password a Random field in the form; Show after deploy + Sensitive puts it behind Reveal on the app page.",
      },
    ],
  },
];
