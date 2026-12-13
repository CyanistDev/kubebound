/** Rows drawn above and below the screen, so fast scrolling shows no gap. */
export const OVERSCAN = 15;

/**
 * Which rows [start, end) of a long table to draw. intoBody: how far the screen top is below the table body's top
 * (negative while the body starts below the screen top); viewport: screen height. All in pixels.
 */
export function windowRange(count: number, rowHeight: number, intoBody: number, viewport: number): [number, number] {
  const height = Math.max(rowHeight, 1);
  const first = Math.floor(Math.max(intoBody, 0) / height);
  const last = Math.ceil(Math.max(intoBody + viewport, 0) / height);
  const start = Math.min(Math.max(0, first - OVERSCAN), count);
  const end = Math.min(count, Math.max(start, last + OVERSCAN));
  return [start, end];
}

/** Spacer rows above the drawn rows: their number has the parity of start, so striping stays on the same rows. */
export function topSpacers(start: number): number {
  return start % 2 === 0 ? 2 : 1;
}
