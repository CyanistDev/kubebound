import type { Health } from "./types";

// The one status vocabulary for apps. Every page —
// My apps, the app page, the admin overview — uses appStatus().

type StatusKey =
  | "deploying" | "starting" | "running" | "attention" | "waiting" | "paused"
  | "expired" | "failed" | "deleting" | "kept" | "rejected" | "unknown" | "other";

export interface LiveHealth { state?: string; reason?: string; unknown?: boolean }

interface Status { key: StatusKey; label: string; color: string; hint: string; reason?: string }

const byState: Record<string, Omit<Status, "reason">> = {
  Deploying: { key: "deploying", label: "Deploying", color: "blue", hint: "KubeBound is creating or updating the app" },
  Ready: { key: "running", label: "Running", color: "green", hint: "everything is applied and ready" },
  Failed: { key: "failed", label: "Failed", color: "red", hint: "applying the app failed" },
  Disabled: { key: "paused", label: "Paused", color: "gray", hint: "scaled to zero; data and settings are kept" },
  Expired: { key: "expired", label: "Expired", color: "orange", hint: "its lifetime ended" },
  PendingApproval: { key: "waiting", label: "Waiting for approval", color: "yellow", hint: "an approver has to confirm it first" },
  Rejected: { key: "rejected", label: "Rejected", color: "red", hint: "an approver said no" },
  Retained: { key: "kept", label: "Volumes kept", color: "orange", hint: "the app is deleted; its data volumes are kept for a while" },
  Deleting: { key: "deleting", label: "Deleting", color: "gray", hint: "removing the app" },
};

/** Status of an app from its stored state, refined by live health while it runs. */
export function appStatus(app: { state: string; health?: LiveHealth | null }): Status {
  const h = app.health;
  if (app.state === "Ready" && h) {
    if (h.unknown) return { key: "unknown", label: "Status unknown", color: "gray", hint: "the cluster did not answer the last check" };
    if (h.state === "Progressing") return { key: "starting", label: "Starting", color: "blue", hint: "pods are starting" };
    if (h.state === "Degraded" || h.state === "Missing") {
      return { key: "attention", label: "Needs attention", color: "red",
        hint: h.state === "Missing" ? "objects are missing in the cluster" : "some parts are not ready", reason: h.reason || (h.state === "Missing" ? "Missing" : undefined) };
    }
  }
  return byState[app.state] ?? { key: "other", label: app.state, color: "gray", hint: "" };
}

/** The app page's full live health in the short form appStatus() reads. */
export function liveHealth(h?: Health | null): LiveHealth | undefined {
  if (!h) return undefined;
  const problem = h.pods.find((p) => p.reason && !p.ready);
  return problem?.reason ? { state: h.state, reason: problem.reason } : { state: h.state };
}
