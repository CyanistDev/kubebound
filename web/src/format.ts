// One way to show dates and people on every page.

const dateFormats = new Map<string, Intl.DateTimeFormat>();

/** "10 Dec 2026, 22:53" in the browser's time zone (or the given one). */
export function formatDate(iso?: string | null, timeZone?: string): string {
  if (!iso) return "";
  const key = timeZone ?? "";
  let f = dateFormats.get(key);
  if (!f) {
    f = new Intl.DateTimeFormat("en-GB", {
      day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", hour12: false, timeZone,
    });
    dateFormats.set(key, f);
  }
  return f.format(new Date(iso));
}

const relative = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ["day", 86400], ["hour", 3600], ["minute", 60],
];

/** "in 7 days", "3 hours ago", "just now". */
export function formatRelative(iso: string, now: Date = new Date()): string {
  const seconds = (new Date(iso).getTime() - now.getTime()) / 1000;
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) return relative.format(Math.round(seconds / size), unit);
  }
  return "just now";
}

/** A person as shown on pages: display name, or the username when there is none. */
export function personName(displayName?: string, username?: string): string {
  return displayName?.trim() || username || "";
}

/** "7d" → "7 days", "12h" → "12 hours" (lifetimes as admins write them). */
export function formatDuration(value: string): string {
  const m = /^(\d+)\s*([mhdw])$/.exec(value.trim());
  if (!m) return value;
  const n = Number(m[1]);
  const unit = { m: "minute", h: "hour", d: "day", w: "week" }[m[2] as "m" | "h" | "d" | "w"];
  return `${n} ${unit}${n === 1 ? "" : "s"}`;
}

/** List order for templates and catalog items: newest published first, never published last; then by name. */
export function byPublishedDesc<T extends { publishedAt: string | null; name: string }>(a: T, b: T): number {
  if (a.publishedAt !== b.publishedAt) {
    if (!a.publishedAt) return 1;
    if (!b.publishedAt) return -1;
    return b.publishedAt.localeCompare(a.publishedAt);
  }
  return a.name.localeCompare(b.name);
}

/** Bytes of a Kubernetes size such as "10Gi", "500M" or "1024" (for sorting); null when it is not a size. */
export function quantityBytes(value: string): number | null {
  const match = /^(\d+(?:\.\d+)?)\s*([KMGTPE]i?)?$/.exec(value.trim());
  if (!match) return null;
  const powers = "KMGTPE";
  const unit = match[2] ?? "";
  const base = unit.endsWith("i") ? 1024 : 1000;
  return Number(match[1]) * (unit ? base ** (powers.indexOf(unit[0]) + 1) : 1);
}
