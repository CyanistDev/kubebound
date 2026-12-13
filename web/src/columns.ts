// Which columns a list shows and how wide they are, remembered per list in this browser (localStorage).
// A column is on by default unless it says `off`; a column without a name (row buttons) is always shown.

import { PAGE_SIZES, type Sort } from "./paging";

export interface ColumnInfo {
  key: string;
  /** Name in the Columns menu; empty = always shown, not in the menu. */
  name: string;
  /** Off until the user turns it on. */
  off?: boolean;
}

export interface ColumnPrefs {
  /** Columns the user switched: true = shown, false = hidden. Others follow their default. */
  shown: Record<string, boolean>;
  /** Widths in pixels after the user resized; empty = the browser sizes the columns. */
  widths: Record<string, number>;
  /** Column the user sorted by; none = the list's own order. */
  sort?: Sort;
  /** Rows per page the user picked; none = the default. */
  pageSize?: number;
}

export const EMPTY_PREFS: ColumnPrefs = { shown: {}, widths: {} };
export const MIN_WIDTH = 60;

interface Storage { getItem(key: string): string | null; setItem(key: string, value: string): void; removeItem(key: string): void }

const storageKey = (list: string) => `kubebound.columns.${list}`;

export function isShown(column: ColumnInfo, prefs: ColumnPrefs): boolean {
  if (!column.name) return true;
  return prefs.shown[column.key] ?? !column.off;
}

export function visible<T extends ColumnInfo>(columns: T[], prefs: ColumnPrefs): T[] {
  return columns.filter((c) => isShown(c, prefs));
}

/** Switches a column on or off; the last named column that is shown stays on. */
export function toggle(columns: ColumnInfo[], prefs: ColumnPrefs, key: string): ColumnPrefs {
  const column = columns.find((c) => c.key === key);
  if (!column || !column.name) return prefs;
  const next = !isShown(column, prefs);
  if (!next && columns.filter((c) => c.name && isShown(c, prefs)).length <= 1) return prefs;
  return { ...prefs, shown: { ...prefs.shown, [key]: next } };
}

export function setWidths(prefs: ColumnPrefs, widths: Record<string, number>): ColumnPrefs {
  const clean: Record<string, number> = {};
  for (const [key, width] of Object.entries(widths)) clean[key] = Math.max(MIN_WIDTH, Math.round(width));
  return { ...prefs, widths: { ...prefs.widths, ...clean } };
}

export function loadPrefs(list: string, storage: Storage | undefined = safeStorage()): ColumnPrefs {
  try {
    const raw = storage?.getItem(storageKey(list));
    if (!raw) return EMPTY_PREFS;
    const data = JSON.parse(raw) as Partial<ColumnPrefs>;
    const shown = data.shown && typeof data.shown === "object" ? data.shown : {};
    const widths = data.widths && typeof data.widths === "object" ? data.widths : {};
    const prefs: ColumnPrefs = { shown, widths };
    if (data.sort && typeof data.sort.key === "string" && typeof data.sort.desc === "boolean") prefs.sort = { key: data.sort.key, desc: data.sort.desc };
    if (typeof data.pageSize === "number" && PAGE_SIZES.includes(data.pageSize)) prefs.pageSize = data.pageSize;
    return prefs;
  } catch {
    return EMPTY_PREFS; // a broken entry falls back to the defaults
  }
}

export function savePrefs(list: string, prefs: ColumnPrefs, storage: Storage | undefined = safeStorage()) {
  try {
    if (!Object.keys(prefs.shown).length && !Object.keys(prefs.widths).length && !prefs.sort && !prefs.pageSize) storage?.removeItem(storageKey(list));
    else storage?.setItem(storageKey(list), JSON.stringify(prefs));
  } catch {
    // storage full or blocked: the choice lasts until the page is left
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}
