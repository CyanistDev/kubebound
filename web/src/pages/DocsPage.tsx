import { ActionIcon, Anchor, Box, CopyButton, Divider, Group, NavLink, Paper, Select, Stack, Text, TextInput, Title, Tooltip, TypographyStylesProvider, UnstyledButton } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { Children, isValidElement, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import Markdown from "react-markdown";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import remarkGfm from "remark-gfm";
import { api, ApiError } from "../api";
import { QueryState } from "../components/common";
import { docTarget, headingId, headings, imageUrl, searchDocs, type DocHeading } from "../docs";

interface DocPage { slug: string; title: string; file: string; text?: string }
interface DocGroup { title: string; pages: DocPage[] }

// Release notes are not a guide file: they are the running version's changelog section (GET /version).
const RELEASE_NOTES: DocPage = { slug: "release-notes", title: "Release notes", file: "" };
const HEADER_OFFSET = 76; // app header (60) + a little air, for sticky columns and anchor jumps

// textOf flattens rendered Markdown children to plain text (heading anchors, copy buttons).
function textOf(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (isValidElement<{ children?: ReactNode }>(node)) return textOf(node.props.children);
  return "";
}

function pageText(slug: string) {
  return async () => {
    if (slug === RELEASE_NOTES.slug) {
      const v = await api.get<{ version: string; notes: string }>("/version");
      return `# Release notes\n\nKubeBound **${v.version}**. What this version changed:\n\n${v.notes.replace(/^## /gm, "## Version ").replace(/^# .*\n/, "")}`;
    }
    try {
      return await api.get<string>(`/docs/pages/${encodeURIComponent(slug)}`); // Markdown, read as text
    } catch (e) {
      throw e instanceof ApiError && e.status === 404 ? new Error("This page does not exist or is not for your role.") : e;
    }
  };
}

// The documentation: page list on the left, the guide in the middle, quick links ("On this page") on the right.
export function DocsPage() {
  const { slug: slugParam } = useParams();
  const location = useLocation();
  const navigate = useNavigate();
  const index = useQuery({ queryKey: ["docs"], queryFn: () => api.get<{ groups: DocGroup[] }>("/docs") });
  const groups = useMemo(() => [...(index.data?.groups ?? []), { title: "About", pages: [RELEASE_NOTES] }], [index.data]);
  const pages = useMemo(() => groups.flatMap((g) => g.pages), [groups]);
  const slug = slugParam ?? pages[0]?.slug ?? "";
  const current = pages.find((p) => p.slug === slug);
  const text = useQuery({ queryKey: ["docs-page", slug], queryFn: pageText(slug), enabled: !!slug && !!index.data });

  const [query, setQuery] = useState("");
  const full = useQuery({ queryKey: ["docs-full"], queryFn: () => api.get<{ groups: DocGroup[] }>("/docs?full=true"), enabled: query.trim().length >= 2 });
  const hits = useMemo(() => searchDocs((full.data?.groups ?? []).flatMap((g) => g.pages.map((p) => ({ slug: p.slug, title: p.title, text: p.text ?? "" }))), query),
    [full.data, query]);

  const toc = useMemo(() => headings(text.data ?? ""), [text.data]);
  const active = useActiveHeading(toc, text.data);
  const slugsByFile = useMemo(() => Object.fromEntries(pages.filter((p) => p.file).map((p) => [p.file, p.slug])), [pages]);

  // Jump to the heading in the address (#…) once the page is shown; otherwise start at the top.
  useEffect(() => {
    if (!text.data) return;
    const id = decodeURIComponent(location.hash.slice(1));
    if (id) document.getElementById(id)?.scrollIntoView();
    else window.scrollTo({ top: 0 });
  }, [text.data, location.hash, slug]);
  useEffect(() => { if (current) document.title = `${current.title} · Docs · KubeBound`; }, [current]);

  const at = pages.findIndex((p) => p.slug === slug);
  const previous = at > 0 ? pages[at - 1] : undefined;
  const next = at >= 0 && at < pages.length - 1 ? pages[at + 1] : undefined;

  const search = (
    <TextInput placeholder="Search docs…" aria-label="Search docs" value={query} onChange={(e) => setQuery(e.currentTarget.value)} mb="sm"
      rightSection={query ? <ActionIcon variant="subtle" size="sm" aria-label="Clear search" onClick={() => setQuery("")}>×</ActionIcon> : null} />
  );

  return (
    <QueryState isLoading={index.isLoading} error={index.error}>
      <Group align="flex-start" wrap="nowrap" gap="lg" className="docs-layout">
        {/* Left: sections (groups of pages) and search. */}
        <Box component="nav" aria-label="Documentation pages" w={{ base: 210, xl: 260 }} visibleFrom="md" className="docs-nav"
          style={{ position: "sticky", top: HEADER_OFFSET, maxHeight: `calc(100vh - ${HEADER_OFFSET + 16}px)`, overflowY: "auto", flexShrink: 0 }}>
          {search}
          {groups.map((g) => (
            <Box key={g.title} mb="sm">
              <Text size="xs" fw={700} c="dimmed" tt="uppercase" px="xs" mb={4}>{g.title}</Text>
              {g.pages.map((p) => (
                <NavLink key={p.slug} component={Link} to={`/docs/${p.slug}`} label={p.title} active={p.slug === slug}
                  onClick={() => setQuery("")} py={4} style={{ borderRadius: 6 }} />
              ))}
            </Box>
          ))}
        </Box>

        {/* Middle: the guide (or search results). */}
        <Box style={{ flex: 1, minWidth: 0 }}>
          <Box hiddenFrom="md" mb="md">
            {search}
            <Select aria-label="Page" data={groups.map((g) => ({ group: g.title, items: g.pages.map((p) => ({ value: p.slug, label: p.title })) }))}
              value={slug} onChange={(v) => v && navigate(`/docs/${v}`)} allowDeselect={false} />
          </Box>
          {query.trim().length >= 2 ? (
            <SearchResults loading={full.isLoading} hits={hits} query={query} onPick={() => setQuery("")} />
          ) : (
            <QueryState isLoading={text.isLoading} error={text.error}>
              <Paper withBorder p={{ base: "md", sm: "xl", xl: 40 }}>
                <TypographyStylesProvider className="docs-content">
                  <GuideMarkdown text={text.data ?? ""} file={current?.file ?? ""} slugsByFile={slugsByFile} />
                </TypographyStylesProvider>
                <Divider my="lg" />
                <Group justify="space-between">
                  {previous ? <Anchor component={Link} to={`/docs/${previous.slug}`}>← {previous.title}</Anchor> : <span />}
                  {next ? <Anchor component={Link} to={`/docs/${next.slug}`}>{next.title} →</Anchor> : <span />}
                </Group>
              </Paper>
            </QueryState>
          )}
        </Box>

        {/* Right: quick links to the headings of this page; the one being read is highlighted. */}
        {toc.length > 0 && query.trim().length < 2 && (
          <Box component="nav" aria-label="On this page" w={{ base: 180, xl: 240 }} visibleFrom="lg" className="docs-toc"
            style={{ position: "sticky", top: HEADER_OFFSET, maxHeight: `calc(100vh - ${HEADER_OFFSET + 16}px)`, overflowY: "auto", flexShrink: 0 }}>
            <Text size="xs" fw={700} c="dimmed" tt="uppercase" mb={6}>On this page</Text>
            <Stack gap={2}>
              {toc.map((h) => (
                <UnstyledButton key={h.id} component="a" href={`#${h.id}`} data-active={h.id === active || undefined}
                  onClick={(e) => { e.preventDefault(); navigate({ hash: h.id }, { replace: true }); document.getElementById(h.id)?.scrollIntoView(); }}
                  style={{
                    fontSize: 13, lineHeight: 1.35, padding: "3px 8px", paddingLeft: h.level === 3 ? 20 : 8, borderRadius: 4,
                    borderLeft: `2px solid ${h.id === active ? "var(--mantine-primary-color-filled)" : "transparent"}`,
                    color: h.id === active ? "var(--mantine-primary-color-filled)" : "var(--mantine-color-dimmed)",
                  }}>
                  {h.text}
                </UnstyledButton>
              ))}
            </Stack>
          </Box>
        )}
      </Group>
    </QueryState>
  );
}

// useActiveHeading follows the reader: the last heading above the upper third of the screen is active.
function useActiveHeading(toc: DocHeading[], key: unknown): string {
  const [active, setActive] = useState("");
  const tocRef = useRef(toc);
  tocRef.current = toc;
  useEffect(() => {
    function update() {
      let current = tocRef.current[0]?.id ?? "";
      for (const h of tocRef.current) {
        const el = document.getElementById(h.id);
        if (el && el.getBoundingClientRect().top <= HEADER_OFFSET + window.innerHeight / 3) current = h.id;
      }
      // At the very bottom the last heading wins, even if it is short.
      if (window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 4 && tocRef.current.length) {
        current = tocRef.current[tocRef.current.length - 1].id;
      }
      setActive(current);
    }
    update();
    window.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update);
    return () => { window.removeEventListener("scroll", update); window.removeEventListener("resize", update); };
  }, [key]);
  return active;
}

function SearchResults({ loading, hits, query, onPick }: { loading: boolean; hits: ReturnType<typeof searchDocs>; query: string; onPick: () => void }) {
  if (loading) return <Text c="dimmed">Searching…</Text>;
  return (
    <Paper withBorder p="md">
      <Title order={2} size="h4" mb="sm">{hits.length ? `Results for "${query.trim()}"` : `Nothing found for "${query.trim()}"`}</Title>
      <Stack gap="sm">
        {hits.map((h) => (
          <Box key={h.slug}>
            <Anchor component={Link} to={`/docs/${h.slug}${h.anchor ? "#" + h.anchor : ""}`} onClick={onPick} fw={600}>
              {h.title}{h.where !== h.title ? ` › ${h.where}` : ""}
            </Anchor>
            {h.snippet && <Text size="sm" c="dimmed">{h.snippet}</Text>}
          </Box>
        ))}
      </Stack>
    </Paper>
  );
}

function Heading({ level, children }: { level: 2 | 3; children: ReactNode }) {
  const id = headingId(textOf(children));
  const Tag = level === 2 ? "h2" : "h3";
  return (
    <Tag id={id} style={{ scrollMarginTop: HEADER_OFFSET }}>
      {children}{" "}
      <Anchor href={`#${id}`} aria-label="Link to this part" c="dimmed" underline="never" fz="sm" className="docs-anchor">#</Anchor>
    </Tag>
  );
}

function GuideMarkdown({ text, file, slugsByFile }: { text: string; file: string; slugsByFile: Record<string, string> }) {
  return (
    <Markdown remarkPlugins={[remarkGfm]} urlTransform={(url) => url}
      components={{
        h1: ({ children }) => <Title order={1} size="h2" mb="md">{children}</Title>,
        h2: ({ children }) => <Heading level={2}>{children}</Heading>,
        h3: ({ children }) => <Heading level={3}>{children}</Heading>,
        a: ({ href = "", children }) => {
          const to = docTarget(href, file, slugsByFile);
          return to.startsWith("/") ? <Anchor component={Link} to={to}>{children}</Anchor> : <Anchor href={to}>{children}</Anchor>;
        },
        img: ({ src = "", alt }) => (
          <img src={imageUrl(src)} alt={alt} loading="lazy"
            style={{ maxWidth: "100%", border: "1px solid var(--mantine-color-default-border)", borderRadius: 8 }} />
        ),
        // Wide tables (e.g. All settings) scroll sideways on their own instead of widening the page.
        table: ({ children }) => (
          <Box style={{ overflowX: "auto", maxWidth: "100%" }} mb="md"><table style={{ marginBottom: 0 }}>{children}</table></Box>
        ),
        pre: ({ children }) => {
          const code = textOf(Children.toArray(children)).replace(/\n$/, "");
          return (
            <Box pos="relative">
              <pre>{children}</pre>
              <CopyButton value={code}>
                {({ copied, copy }) => (
                  <Tooltip label={copied ? "Copied" : "Copy"} withArrow>
                    <ActionIcon variant="default" size="sm" onClick={copy} aria-label="Copy" pos="absolute" top={8} right={8}>
                      {copied ? "✓" : "⧉"}
                    </ActionIcon>
                  </Tooltip>
                )}
              </CopyButton>
            </Box>
          );
        },
      }}>
      {text}
    </Markdown>
  );
}
