/** Days an audit object/text search covers when no From date is set (searching every entry is slow). */
const TEXT_SEARCH_DAYS = 30;

/** The From date to send: the chosen one; for an object/text search without one, 30 days back unless "all time". */
export function textSearchFrom(f: { from: string; object: string; q: string; allTime: boolean }, now: Date): string {
  if (f.from || f.allTime || !(f.object.trim() || f.q.trim())) return f.from;
  const start = new Date(now.getTime() - TEXT_SEARCH_DAYS * 86400000);
  return start.toISOString().slice(0, 10);
}
