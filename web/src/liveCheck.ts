import type { TemplateSpec } from "./types";

/** One YAML file rendered on its own with sample values (POST /templates/check, `files`). */
export interface FileCheck { name: string; sample: string; problem?: string; objects: number }

/** The template editor's live check: problems, variables, the whole sample render and one result per file. */
export interface TemplateCheck { problems?: string; variables: string[]; sample?: string; sampleError?: string; objects: number; files?: FileCheck[] }

/**
 * Which file the last edit touched: its name when exactly one file's text changed and nothing else did (then only
 * that file is checked again), otherwise null (check everything: first load, a setting, two files, add/remove/rename).
 */
export function changedFile(before: TemplateSpec | null, after: TemplateSpec): string | null {
  const a = before?.files ?? [];
  const b = after.files ?? [];
  if (!before || a.length !== b.length || a.some((f, i) => f.name !== b[i].name)) return null;
  const rest = (s: TemplateSpec) => JSON.stringify({ ...s, files: undefined });
  if (rest(before) !== rest(after)) return null;
  const changed = b.filter((f, i) => f.content !== a[i].content);
  return changed.length === 1 ? changed[0].name : null;
}
