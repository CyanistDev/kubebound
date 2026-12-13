import { Box, Button, Checkbox, Group, Menu, Pagination, Select, Table, Text, UnstyledButton } from "@mantine/core";
import { useMemo, useRef, useState, type ReactNode } from "react";
import { EMPTY_PREFS, loadPrefs, savePrefs, setWidths, toggle, visible, isShown, type ColumnInfo, type ColumnPrefs } from "../columns";
import { DEFAULT_PAGE_SIZE, nextSort, PAGE_SIZES, pageOf, sortRows, type Sort, type SortValue } from "../paging";
import { WindowedRows } from "./WindowedRows";

export interface Column<T> extends ColumnInfo {
  /** Header content; defaults to the name. */
  header?: ReactNode;
  /** Shown after the header text (a help button); kept outside the sort button. */
  help?: ReactNode;
  /** What the column sorts by; without it the header is not clickable. */
  sort?: (row: T) => SortValue;
  render: (row: T) => ReactNode;
}

/**
 * The one list table: columns can be resized (drag the header edge, or focus it and use the arrow keys) and
 * switched on/off in the Columns menu; both are remembered per list (`id`) in this browser. Long lists draw only
 * the rows near the screen (WindowedRows). `toolbar` sits left of the Columns button (search, filters).
 * Speed: the rows are drawn again only when `rows`, `columns`, `rowKey` or the column choices change, so typing in
 * a filter box does not redraw a long list. Pass stable values: memoized rows, module-level or memoized columns,
 * and a module-level `rowKey` such as `byId`.
 * Sorting and pages: a click on a sortable header sorts the whole list (all pages), then flips the direction; the
 * list shows 15 rows a page unless the user picks 25, 50 or 100. Both are remembered with the column choices.
 * `defaultSort` is the order before the user picks one; `paged={false}` for lists that load page by page themselves.
 */
export function DataTable<T>({ id, columns, rows, rowKey, toolbar, highlight = true, miw, defaultSort, paged = true }: {
  id: string;
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  toolbar?: ReactNode;
  highlight?: boolean;
  miw?: number;
  defaultSort?: Sort;
  paged?: boolean;
}) {
  const [prefs, setPrefsState] = useState<ColumnPrefs>(() => loadPrefs(id));
  const headers = useRef<Record<string, HTMLTableCellElement | null>>({});
  const shown = useMemo(() => visible(columns, prefs), [columns, prefs]);
  const sized = shown.every((c) => prefs.widths[c.key]);
  const named = columns.filter((c) => c.name);

  // The whole list is sorted first, then cut into pages, so the order holds across pages.
  const sortable = (key?: string) => columns.find((c) => c.key === key && c.sort && isShown(c, prefs));
  const sort = sortable(prefs.sort?.key) ? prefs.sort : defaultSort;
  const sortColumn = sortable(sort?.key);
  const sorted = useMemo(() => (sortColumn?.sort ? sortRows(rows, sortColumn.sort, sort!.desc) : rows), [rows, sortColumn, sort]);
  const pageSize = prefs.pageSize ?? DEFAULT_PAGE_SIZE;
  // Back to page 1 when the list, the order or the page size changes (no effect needed: the page belongs to a state).
  const pageState = `${rows.length}|${sort?.key}|${sort?.desc}|${pageSize}`;
  const [pageAt, setPageAt] = useState({ page: 1, state: pageState });
  const current = paged ? pageOf(sorted, pageAt.state === pageState ? pageAt.page : 1, pageSize) : { rows: sorted, pages: 1, page: 1 };

  function setPrefs(next: ColumnPrefs) {
    setPrefsState(next);
    savePrefs(id, next);
  }

  // The first resize fixes every shown column at its current width, so only the dragged one moves.
  function currentWidths(): Record<string, number> {
    const widths: Record<string, number> = {};
    for (const c of shown) widths[c.key] = prefs.widths[c.key] ?? headers.current[c.key]?.offsetWidth ?? 120;
    return widths;
  }

  function startDrag(key: string, event: React.PointerEvent) {
    event.preventDefault();
    const startX = event.clientX;
    const base = currentWidths();
    let latest = setWidths(prefs, base);
    let frame = 0;
    // One redraw per screen frame, however many pointer events arrive (long lists stay smooth while dragging).
    const move = (e: PointerEvent) => {
      latest = setWidths(latest, { [key]: base[key] + e.clientX - startX });
      if (!frame) frame = requestAnimationFrame(() => { frame = 0; setPrefsState(latest); });
    };
    const up = () => {
      cancelAnimationFrame(frame);
      setPrefsState(latest);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      savePrefs(id, latest);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  function keyResize(key: string, event: React.KeyboardEvent) {
    const step = event.key === "ArrowRight" ? 16 : event.key === "ArrowLeft" ? -16 : 0;
    if (!step) return;
    event.preventDefault();
    const base = currentWidths();
    setPrefs(setWidths(setWidths(prefs, base), { [key]: base[key] + step }));
  }

  const body = useMemo(() => (
    <WindowedRows items={current.rows} columns={shown.length} render={(row) => (
      <Table.Tr key={rowKey(row)}>
        {shown.map((c) => <Table.Td key={c.key} style={sized ? { overflowWrap: "anywhere" } : undefined}>{c.render(row)}</Table.Td>)}
      </Table.Tr>
    )} />
  ), [current.rows, shown, rowKey, sized]);
  const total = shown.reduce((sum, c) => sum + (prefs.widths[c.key] ?? 0), 0);
  return (
    <>
      <Group justify="space-between" align="flex-end" mb="sm" gap="sm">
        <Group gap="sm">{toolbar}</Group>
        {named.length > 1 && (
          <Menu closeOnItemClick={false} position="bottom-end" withinPortal>
            <Menu.Target><Button variant="default" size="xs">Columns</Button></Menu.Target>
            <Menu.Dropdown>
              {named.map((c) => (
                <Menu.Item key={c.key} onClick={() => setPrefs(toggle(columns, prefs, c.key))}>
                  <Checkbox label={c.name} checked={isShown(c, prefs)} readOnly tabIndex={-1} style={{ pointerEvents: "none" }} />
                </Menu.Item>
              ))}
              <Menu.Divider />
              <Menu.Item onClick={() => setPrefs(EMPTY_PREFS)}>Reset columns</Menu.Item>
            </Menu.Dropdown>
          </Menu>
        )}
      </Group>
      <Table.ScrollContainer minWidth={miw ?? 0} type="native">
        <Table striped highlightOnHover={highlight} withTableBorder
          style={sized ? { tableLayout: "fixed", width: total, minWidth: "100%" } : undefined}>
          <Table.Thead>
            <Table.Tr>
              {shown.map((c) => {
                const label = c.name || (typeof c.header === "string" ? c.header : "");
                const by = sort?.key === c.key ? (sort.desc ? "descending" : "ascending") : undefined;
                return (
                <Table.Th key={c.key} ref={(el) => { headers.current[c.key] = el; }} aria-sort={c.sort ? by ?? "none" : undefined}
                  style={{ position: "relative", width: sized ? prefs.widths[c.key] : undefined }}>
                  {c.sort && label ? (
                    <Group gap={4} wrap="nowrap">
                      <UnstyledButton onClick={() => setPrefs({ ...prefs, sort: nextSort(sort, c.key) })} title={`Sort by ${label}`}
                        style={{ font: "inherit", color: "inherit", letterSpacing: "inherit", textTransform: "inherit", whiteSpace: "nowrap" }}>
                        {label} <Text span size="xs" c={by ? undefined : "dimmed"} opacity={by ? 1 : 0.4} aria-hidden>{by === "descending" ? "▼" : by ? "▲" : "↕"}</Text>
                      </UnstyledButton>
                      {c.help}
                    </Group>
                  ) : c.help ? <Group gap={4} wrap="nowrap">{c.header ?? c.name}{c.help}</Group> : c.header ?? c.name}
                  {c.name && (
                    <Box visibleFrom="sm" role="separator" aria-orientation="vertical" aria-label={`Resize ${c.name}`} tabIndex={0}
                      onPointerDown={(e) => startDrag(c.key, e)} onKeyDown={(e) => keyResize(c.key, e)}
                      style={{ position: "absolute", top: 0, right: -4, width: 8, height: "100%", cursor: "col-resize", zIndex: 1, touchAction: "none" }} />
                  )}
                </Table.Th>
                );
              })}
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>{body}</Table.Tbody>
        </Table>
      </Table.ScrollContainer>
      {paged && sorted.length > PAGE_SIZES[0] && (
        <Group justify="space-between" mt="sm" gap="sm">
          <Text size="sm" c="dimmed">
            {(current.page - 1) * pageSize + 1}–{Math.min(current.page * pageSize, sorted.length)} of {sorted.length}
          </Text>
          <Group gap="sm">
            {current.pages > 1 && <Pagination size="sm" total={current.pages} value={current.page} onChange={(page) => setPageAt({ page, state: pageState })}
              getControlProps={(control) => ({ "aria-label": `${control} page` })} getItemProps={(page) => ({ "aria-label": `page ${page}` })} />}
            <Group gap={6} wrap="nowrap">
              <Text size="sm" c="dimmed">Rows per page</Text>
              <Select size="xs" w={76} aria-label="Rows per page" allowDeselect={false} data={PAGE_SIZES.map(String)} value={String(pageSize)}
                onChange={(v) => setPrefs({ ...prefs, pageSize: Number(v) === DEFAULT_PAGE_SIZE ? undefined : Number(v) })} />
            </Group>
          </Group>
        </Group>
      )}
    </>
  );
}

/** rowKey for rows with an id. */
export const byId = (row: { id: string | number }) => String(row.id);
