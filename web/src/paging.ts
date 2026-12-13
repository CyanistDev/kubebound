/** Rows per page a list may show; the first is the default. */
export const PAGE_SIZES = [15, 25, 50, 100];
export const DEFAULT_PAGE_SIZE = PAGE_SIZES[0];

/** What a column sorts by: text, a number, or nothing (empty rows go last). */
export type SortValue = string | number | null | undefined;
export interface Sort { key: string; desc: boolean }
/** Default order of the Templates and Catalog items lists. */
export const NEWEST_PUBLISHED: Sort = { key: "publishedAt", desc: true };

/** A sorted copy of the rows; empty values last in both directions, equal values keep their order. */
export function sortRows<T>(rows: T[], value: (row: T) => SortValue, desc: boolean): T[] {
  const empty = (v: SortValue) => v === null || v === undefined || v === "";
  return [...rows].sort((a, b) => {
    const x = value(a), y = value(b);
    if (empty(x) || empty(y)) return empty(x) === empty(y) ? 0 : empty(x) ? 1 : -1;
    const order = typeof x === "number" && typeof y === "number"
      ? x - y
      : String(x).localeCompare(String(y), undefined, { numeric: true, sensitivity: "base" });
    return desc ? -order : order;
  });
}

/** Sort after a click on a column header: a new column starts ascending, the same column flips. */
export function nextSort(current: Sort | undefined, key: string): Sort {
  return { key, desc: current?.key === key ? !current.desc : false };
}

/** True when every word of the query is found in one of the texts (case ignored). */
export function matchesSearch(query: string, texts: (string | undefined)[]): boolean {
  const haystack = texts.filter(Boolean).join(" ").toLowerCase();
  return query.toLowerCase().split(/\s+/).filter(Boolean).every((word) => haystack.includes(word));
}

/** The rows of one page (pages count from 1) and the number of pages (at least 1). */
export function pageOf<T>(items: T[], page: number, size = DEFAULT_PAGE_SIZE): { rows: T[]; pages: number; page: number } {
  const pages = Math.max(1, Math.ceil(items.length / size));
  const current = Math.min(Math.max(1, page), pages);
  return { rows: items.slice((current - 1) * size, current * size), pages, page: current };
}
