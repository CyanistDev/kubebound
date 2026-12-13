import { useEffect, useRef, useState, type ReactNode } from "react";
import { topSpacers, windowRange } from "../windowing";

/** Lists up to this many rows are drawn in full. */
export const WINDOW_FROM = 200;

/**
 * Table rows for long lists: draws only the rows near the screen and keeps the table's full height with two
 * spacer rows, so scrolling, the scroll bar and striping look as before. Lists up to WINDOW_FROM rows are drawn
 * in full. Use inside <Table.Tbody>.
 */
export function WindowedRows<T>({ items, render, columns }: { items: T[]; render: (item: T, index: number) => ReactNode; columns: number }) {
  const top = useRef<HTMLTableRowElement>(null);
  const rowHeight = useRef(44);
  const [range, setRange] = useState<[number, number]>([0, Math.min(items.length, 60)]);
  const windowed = items.length > WINDOW_FROM;
  const update = useRef<() => void>(() => {});

  // After the drawn rows change, check again: their real height can move the spacers, so the rows on screen
  // differ from the ones just drawn (e.g. right after jumping to the end). Stops once the range is stable.
  useEffect(() => update.current(), [range]);

  useEffect(() => {
    if (!windowed) return;
    const check = () => {
      const spacer = top.current;
      const body = spacer?.parentElement;
      if (!spacer || !body) return;
      // Average height of the rows drawn now (rows differ a little; the average keeps the scroll bar steady).
      const drawn = Array.from(body.children).filter((row) => !(row as HTMLElement).dataset.spacer) as HTMLElement[];
      if (drawn.length) {
        const average = drawn.reduce((sum, row) => sum + row.offsetHeight, 0) / drawn.length;
        // Small differences are ignored, so the table height (and the scroll bar) does not keep jumping.
        if (Math.abs(average - rowHeight.current) > rowHeight.current * 0.05) rowHeight.current = average;
      }
      const bodyTop = body.getBoundingClientRect().top;
      const next = windowRange(items.length, rowHeight.current, -bodyTop, window.innerHeight);
      setRange((now) => (now[0] === next[0] && now[1] === next[1] ? now : next));
    };
    update.current = check;
    check();
    window.addEventListener("scroll", check, { passive: true });
    window.addEventListener("resize", check);
    return () => {
      update.current = () => {};
      window.removeEventListener("scroll", check);
      window.removeEventListener("resize", check);
    };
  }, [windowed, items.length]);

  if (!windowed) return <>{items.map(render)}</>;
  const [start, end] = range;
  const spacer = (height: number) => <td colSpan={columns} style={{ height, padding: 0, border: 0 }} />;
  return (
    <>
      <tr ref={top} data-spacer="1" aria-hidden="true">{start > 0 && spacer(start * rowHeight.current)}</tr>
      {topSpacers(start) === 2 && <tr data-spacer="1" aria-hidden="true" />}
      {items.slice(start, end).map((item, i) => render(item, start + i))}
      <tr data-spacer="1" aria-hidden="true">{end < items.length && spacer((items.length - end) * rowHeight.current)}</tr>
    </>
  );
}
