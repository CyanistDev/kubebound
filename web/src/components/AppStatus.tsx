import { Badge, Tooltip } from "@mantine/core";
import { appStatus, type LiveHealth } from "../status";

// Status badge: the plain word from appStatus() (src/status.ts), the technical
// state in the tooltip.

export function AppStateBadge({ app, health }: { app: { state: string }; health?: LiveHealth | null }) {
  const s = appStatus({ state: app.state, health });
  const technical = health?.state && app.state === "Ready" ? `${app.state} · live: ${health.state}` : app.state;
  return (
    <Tooltip label={`${s.hint}${s.hint ? " — " : ""}${technical}`} withArrow>
      <Badge color={s.color}>{s.label}</Badge>
    </Tooltip>
  );
}

/** "expires in 2 days" badge when an app expires within `withinDays` (default 3). */
export function ExpiryBadge({ expiresAt, pinned, withinDays = 3 }: { expiresAt?: string | null; pinned?: boolean; withinDays?: number }) {
  if (!expiresAt || pinned) return null;
  const ms = new Date(expiresAt).getTime() - Date.now();
  if (ms > withinDays * 86400000) return null;
  const hours = Math.round(ms / 3600000);
  const text = ms <= 0 ? "expired" : hours >= 48 ? `expires in ${Math.round(hours / 24)} days` : `expires in ${Math.max(hours, 1)} h`;
  return <Badge color={ms <= 0 ? "red" : "orange"} variant="light">{text}</Badge>;
}
