// KubeBound look: warm paper background, clay accent, serif headings.
// Everything visual lives here (plus theme.css for the few things Mantine's theme
// object cannot express). Pages use theme tokens only. This file is also the hook
// for planned white-labeling.
import {
  AppShell, Alert, Badge, Card, Paper, PasswordInput, Table, Tabs, Title,
  createTheme, defaultVariantColorsResolver,
  type CSSVariablesResolver, type MantineColorsTuple, type VariantColorsResolver,
} from "@mantine/core";

// Accent ("clay"). Shade 6 = light-mode primary, 5 = dark-mode primary.
const clay: MantineColorsTuple = ["#FBF1EC", "#F6E2D8", "#EDC3B1", "#E3A388", "#D98866", "#D7774F", "#B0512E", "#93432A", "#763622", "#5A291A"];

// Muted status palettes. Shade 0 ≈ light background, 4 ≈ dark-mode text,
// 6 = light-mode text, 8 ≈ dark-mode background. Overriding Mantine's names means
// existing color="green"/"red"/… in page code changes look without page edits.
const green: MantineColorsTuple = ["#E8EEDD", "#D7E3C6", "#C1D3A6", "#B6D099", "#A9C98A", "#6F8F4C", "#4A6830", "#3D5728", "#2E3A24", "#222B1B"];
const blue: MantineColorsTuple = ["#E3EAF3", "#CFDAE9", "#B6C8E2", "#A9C1E2", "#9DB8E0", "#5F7FAE", "#3F5E88", "#344E72", "#26303F", "#1C232E"];
const red: MantineColorsTuple = ["#FBEDEB", "#F6D7D3", "#F2B6B0", "#F2A39C", "#F0928A", "#C2514A", "#A3322B", "#872923", "#3F2422", "#2E1A18"];
const amber: MantineColorsTuple = ["#F6EBD6", "#EEDCB8", "#E9CB8E", "#E6C17A", "#E3B866", "#B07A1E", "#8A5D12", "#6F4A0E", "#3B3020", "#2B2317"];
// Warm greys for "gray" (unknown states, default borders) and the dark scheme.
const gray: MantineColorsTuple = ["#F7F5EF", "#EEEBE2", "#E3DFD3", "#CFCBC1", "#B3AEA3", "#8F8A7F", "#6E6A60", "#57534B", "#3F3C36", "#22211E"];
const dark: MantineColorsTuple = ["#ECE9E1", "#CFCBC1", "#A29E93", "#8A867C", "#4A4741", "#3A3833", "#272622", "#1E1D1A", "#191815", "#121110"];

// Light badges/alerts use the palette's own soft background (shade 0 / dark: shade 8)
// instead of Mantine's transparent tint, so they match the mockup exactly.
const statusColors = ["green", "blue", "red", "orange", "yellow", "gray", "clay"];
const variantColorResolver: VariantColorsResolver = (input) => {
  const base = defaultVariantColorsResolver(input);
  const color = input.color ?? input.theme.primaryColor;
  if (input.variant === "light" && statusColors.includes(color)) {
    return { ...base, background: `var(--kb-${color}-bg)`, hover: `var(--kb-${color}-bg)`, color: `var(--kb-${color}-fg)` };
  }
  return base;
};

const statusVars = (scheme: "light" | "dark") => {
  const palettes: Record<string, MantineColorsTuple> = { green, blue, red, orange: amber, yellow: amber, gray, clay };
  const vars: Record<string, string> = {};
  for (const [name, p] of Object.entries(palettes)) {
    vars[`--kb-${name}-bg`] = scheme === "light" ? p[0] : name === "clay" ? "#3A2A23" : name === "gray" ? "#34322D" : p[8];
    vars[`--kb-${name}-fg`] = scheme === "light" ? (name === "clay" ? clay[7] : p[6]) : name === "gray" ? dark[2] : p[4];
  }
  return vars;
};

// Page-level colours. "body" = surface (cards, header); --kb-page-bg = paper.
export const cssVariablesResolver: CSSVariablesResolver = () => ({
  variables: {},
  light: {
    "--mantine-color-body": "#FFFFFF",
    "--mantine-color-text": "#22211E",
    "--mantine-color-dimmed": "#6E6A60",
    "--mantine-color-default-border": "#E3DFD3",
    "--mantine-color-anchor": clay[6],
    "--mantine-color-error": red[6], // form errors (Mantine's default shade, set here so both schemes are explicit)
    "--kb-page-bg": "#F5F3EC",
    "--kb-sunk": "#EEEBE2",
    "--kb-accent-soft": clay[0],
    ...statusVars("light"),
  },
  dark: {
    "--mantine-color-body": "#272622",
    "--mantine-color-text": "#ECE9E1",
    "--mantine-color-dimmed": "#A29E93",
    "--mantine-color-default-border": "#3A3833",
    "--mantine-color-anchor": "#E08A63",
    "--mantine-color-error": red[4], // Mantine's default (shade 8) is our dark background tint: unreadable
    "--kb-page-bg": "#1E1D1A",
    "--kb-sunk": "#191815",
    "--kb-accent-soft": "#3A2A23",
    ...statusVars("dark"),
  },
});

export const theme = createTheme({
  colors: { clay, green, blue, red, orange: amber, yellow: amber, gray, dark },
  primaryColor: "clay",
  primaryShade: { light: 6, dark: 5 },
  variantColorResolver,

  fontFamily: "Inter, system-ui, -apple-system, 'Segoe UI', sans-serif",
  fontFamilyMonospace: "'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace",
  headings: {
    fontFamily: "'Source Serif 4 Variable', Georgia, serif",
    fontWeight: "500",
    sizes: {
      h2: { fontSize: "30px", lineHeight: "1.25" },
      h4: { fontSize: "21px", lineHeight: "1.3", fontWeight: "600" },
      h5: { fontSize: "18px", lineHeight: "1.35", fontWeight: "600" },
      h6: { fontSize: "16px", lineHeight: "1.4", fontWeight: "600" },
    },
  },
  fontSizes: { sm: "14px" },
  radius: { md: "10px" },
  defaultRadius: "md",

  components: {
    // The eye button of password fields needs a name for screen readers.
    PasswordInput: PasswordInput.extend({
      defaultProps: { visibilityToggleButtonProps: { "aria-label": "Show or hide" } },
    }),
    // Paper/page background split: main + navbar on paper, header stays surface.
    AppShell: AppShell.extend({
      styles: {
        main: { background: "var(--kb-page-bg)" },
        navbar: { background: "var(--kb-page-bg)" },
      },
    }),
    // Borders, not shadows.
    Card: Card.extend({ defaultProps: { shadow: "none", radius: "md" } }),
    Paper: Paper.extend({ defaultProps: { shadow: "none", radius: "md" } }),
    // Status badges: light pill with a dot (dot in theme.css).
    Badge: Badge.extend({ defaultProps: { variant: "light", radius: "xl" }, styles: { root: { textTransform: "none", fontWeight: 600 } } }),
    // Tables: compact, muted small-caps headers, warm stripes/hover.
    Table: Table.extend({
      defaultProps: { stripedColor: "var(--kb-page-bg)", highlightOnHoverColor: "var(--kb-accent-soft)", verticalSpacing: "sm" },
      styles: { th: { fontSize: "12px", fontWeight: 600, textTransform: "uppercase", letterSpacing: "0.04em", color: "var(--mantine-color-dimmed)" } },
    }),
    Tabs: Tabs.extend({ defaultProps: { color: "clay" } }),
    Alert: Alert.extend({ defaultProps: { variant: "light" } }),
    Title: Title.extend({ styles: { root: { letterSpacing: "-0.015em" } } }),
  },
});
