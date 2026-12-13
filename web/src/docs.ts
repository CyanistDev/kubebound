// Helpers of the Docs page: heading anchors, quick links, search and links between pages.

export interface DocHeading { level: 2 | 3; text: string; id: string }
interface DocPageText { slug: string; title: string; text: string }
interface DocHit { slug: string; title: string; anchor: string; where: string; snippet: string }

// headingId: lower case, punctuation removed, spaces to "-". Same rule as docs.HeadingID in Go
//, whose test checks every link in the guide.
export function headingId(text: string): string {
  return text.trim().toLowerCase().replace(/[`*]/g, "").replace(/[^\p{L}\p{N} _-]/gu, "").replace(/ /g, "-");
}

// plainHeading removes inline Markdown from a heading line.
function plainHeading(text: string): string {
  return text.replace(/`/g, "").replace(/\*\*/g, "").trim();
}

// headings lists the ## and ### headings outside ``` blocks (the quick links on the right).
export function headings(markdown: string): DocHeading[] {
  const out: DocHeading[] = [];
  let inCode = false;
  for (const line of markdown.split("\n")) {
    if (line.trim().startsWith("```")) { inCode = !inCode; continue; }
    if (inCode) continue;
    const m = /^(##|###) (.+)$/.exec(line);
    if (m) out.push({ level: m[1].length as 2 | 3, text: plainHeading(m[2]), id: headingId(m[2]) });
  }
  return out;
}

// sections splits a page into (heading, text) parts for search.
function sections(markdown: string): { heading: string; id: string; text: string }[] {
  const parts = [{ heading: "", id: "", text: "" }];
  let inCode = false;
  for (const line of markdown.split("\n")) {
    if (line.trim().startsWith("```")) inCode = !inCode;
    const m = !inCode && /^(##|###) (.+)$/.exec(line);
    if (m) parts.push({ heading: plainHeading(m[2]), id: headingId(m[2]), text: "" });
    else if (!line.startsWith("# ")) parts[parts.length - 1].text += line + "\n";
  }
  return parts.map((p) => ({ ...p, text: plainText(p.text) }));
}

// plainText turns Markdown into readable text for search: no **, `, table pipes, link targets or images.
function plainText(markdown: string): string {
  return markdown
    .replace(/!\[[^\]]*\]\([^)]*\)/g, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/^\|?\s*-{3}[-|\s]*$/gm, "")
    .replace(/[*`]/g, "")
    .replace(/\s*\|\s*/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

function snippetAround(plain: string, at: number): string {
  const start = Math.max(0, at - 50);
  return (start > 0 ? "…" : "") + plain.slice(start, start + 140).trim() + (start + 140 < plain.length ? "…" : "");
}

// searchDocs finds a query in titles (best), headings, then text. One hit per page, at its best place.
export function searchDocs(pages: DocPageText[], query: string): DocHit[] {
  const q = query.trim().toLowerCase();
  if (q.length < 2) return [];
  const scored: { hit: DocHit; score: number }[] = [];
  pages.forEach((page, order) => {
    let best: { hit: DocHit; score: number } | null = null;
    const consider = (score: number, hit: DocHit) => { if (!best || score > best.score) best = { hit, score }; };
    if (page.title.toLowerCase().includes(q)) consider(300, { slug: page.slug, title: page.title, anchor: "", where: page.title, snippet: "" });
    for (const part of sections(page.text)) {
      if (part.heading.toLowerCase().includes(q)) {
        consider(200, { slug: page.slug, title: page.title, anchor: part.id, where: part.heading, snippet: snippetAround(part.text, 0) });
      }
      const at = part.text.toLowerCase().indexOf(q);
      if (at >= 0) consider(100, { slug: page.slug, title: page.title, anchor: part.id, where: part.heading || page.title, snippet: snippetAround(part.text, at) });
    }
    if (best) scored.push({ ...(best as { hit: DocHit; score: number }), score: (best as { score: number }).score - order / 1000 });
  });
  return scored.sort((a, b) => b.score - a.score).slice(0, 20).map((s) => s.hit);
}

// docTarget turns a link inside a page into where the app should go: relative .md files become /docs/<slug>.
export function docTarget(href: string, fromFile: string, slugsByFile: Record<string, string>): string {
  if (href.startsWith("#") || href.startsWith("/") || /^[a-z]+:/i.test(href)) return href;
  const [file, anchor] = href.split("#");
  const parts = fromFile.split("/").slice(0, -1);
  for (const piece of file.split("/")) {
    if (piece === "..") parts.pop();
    else if (piece !== "." && piece !== "") parts.push(piece);
  }
  const slug = slugsByFile[parts.join("/")];
  if (!slug) return href;
  return `/docs/${slug}${anchor ? "#" + anchor : ""}`;
}

// imageUrl serves the guide's screenshots (written ../../images/<name> so Git hosts show them too).
export function imageUrl(src: string): string {
  const m = /images\/([a-z0-9-]+\.(png|jpg))$/.exec(src);
  return m ? `/api/v1/docs/images/${m[1]}` : src;
}
