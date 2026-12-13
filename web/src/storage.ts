// Path and size helpers for the storage explorer (pure, tested in storage.test.ts).

/** "a/b" + "c" → "a/b/c"; the top folder is "". */
export function joinPath(folder: string, name: string): string {
  return folder ? `${folder}/${name}` : name;
}

/** Breadcrumbs for a folder: [{name: volume, path: ""}, {name: "a", path: "a"}, {name: "b", path: "a/b"}]. */
export function crumbs(volume: string, folder: string): { name: string; path: string }[] {
  const out = [{ name: volume, path: "" }];
  let path = "";
  for (const part of folder.split("/").filter(Boolean)) {
    path = joinPath(path, part);
    out.push({ name: part, path });
  }
  return out;
}

/** A file name is one path part: no slashes, not "." or "..". Returns the problem, or "" when it is fine. */
export function nameProblem(name: string): string {
  const n = name.trim();
  if (!n) return "Enter a name";
  if (n.includes("/") || n.includes("\\")) return "A name cannot contain / or \\";
  if (n === "." || n === "..") return "Not a valid name";
  return "";
}

const units = ["B", "KiB", "MiB", "GiB", "TiB"];

/** 1536 → "1.5 KiB". */
export function formatSize(bytes: number): string {
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return unit === 0 ? `${value} B` : `${value.toFixed(value < 10 ? 1 : 0)} ${units[unit]}`;
}

/** The download address (a plain link: the browser streams it to disk; the session cookie authorises it). */
export function downloadURL(appId: string, volume: string, path: string): string {
  return `/api/v1/apps/${appId}/volumes/${encodeURIComponent(volume)}/download?path=${encodeURIComponent(path)}`;
}
