import { Alert, Badge, Box, Button, Code, Collapse, Drawer, Group, Loader, Paper, ScrollArea, Stack, Text, Textarea, TypographyStylesProvider } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { Link, useLocation } from "react-router-dom";
import { api, errorText } from "../api";

// The AI assistant. The chat lives in this browser tab only
// (sessionStorage); the server keeps nothing. Changes come back as cards that this panel sends itself after the
// user presses Confirm, so they go through the normal API with the normal checks and audit.

interface ModelMessage { role: string; content: string; tool_calls?: unknown[]; tool_call_id?: string }
interface Card { id: string; title: string; lines: string[] | null; method: string; path: string; body?: unknown; danger: boolean; details?: string }
interface Question { text: string; options: string[] }
interface Answer { messages: ModelMessage[]; text: string; cards: Card[]; question?: Question; steps: number }

// What the panel shows: the user's words, answers, cards and notes.
type Entry =
  | { kind: "user"; text: string }
  | { kind: "answer"; text: string }
  | { kind: "card"; card: Card; state: "open" | "done" | "cancelled" | "failed"; note?: string }
  | { kind: "question"; question: Question; answered: boolean }
  | { kind: "error"; text: string };

interface Chat { history: ModelMessage[]; entries: Entry[] }

// One chat per signed-in user (the key carries the user id); logging out removes it (Layout).
export const STORAGE_PREFIX = "kubebound.assistant.";
const STARTERS = ["What can I deploy?", "How are my apps doing?", "Why is my app not starting?", "Anything waiting for my approval?"];
// Extra starters for template and catalog item authors.
const AUTHOR_STARTERS = ["Create a template and catalog item for a database", "Which catalog items have no apps?"];

function loadChat(key: string): Chat {
  try {
    const saved = sessionStorage.getItem(key);
    if (saved) return JSON.parse(saved) as Chat;
  } catch { /* a broken entry starts a new chat */ }
  return { history: [], entries: [] };
}

// The prepared call, exactly as the card shows it.
function sendCard(card: Card) {
  switch (card.method) {
    case "POST": return api.post(card.path, card.body);
    case "PUT": return api.put(card.path, card.body);
    case "DELETE": return api.delete(card.path);
    default: return Promise.reject(new Error(`unexpected method ${card.method}`));
  }
}

export function AssistantPanel({ userId, author, opened, onClose }: { userId: string; author: boolean; opened: boolean; onClose: () => void }) {
  const storageKey = STORAGE_PREFIX + userId;
  const [chat, setChat] = useState<Chat>(() => loadChat(storageKey));
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const location = useLocation();
  const queryClient = useQueryClient();
  const bottom = useRef<HTMLDivElement>(null);

  // 1. Keep the chat for this tab and scroll to the newest entry.
  useEffect(() => { sessionStorage.setItem(storageKey, JSON.stringify(chat)); }, [chat, storageKey]);
  // Opening scrolls too, once the drawer has slid in (its content is only there after the open animation).
  const toBottom = () => {
    const viewport = bottom.current?.closest(".mantine-ScrollArea-viewport");
    if (viewport) viewport.scrollTop = viewport.scrollHeight;
    else bottom.current?.scrollIntoView({ block: "end" });
  };
  useEffect(toBottom, [chat.entries.length, busy, opened]);

  // 2. Ask one question; the answer adds model messages to the history and entries to the panel.
  async function ask(question: string) {
    const q = question.trim();
    if (!q || busy) return;
    setText("");
    setBusy(true);
    const before = chat;
    setChat({ ...before, entries: [...before.entries, { kind: "user", text: q }] });
    try {
      const answer = await api.post<Answer>("/assistant/chat", { history: before.history, question: q, page: location.pathname });
      const added: Entry[] = [];
      if (answer.text) added.push({ kind: "answer", text: answer.text });
      for (const card of answer.cards) added.push({ kind: "card", card, state: "open" });
      if (answer.question) added.push({ kind: "question", question: answer.question, answered: false });
      setChat((c) => ({ history: [...before.history, ...answer.messages], entries: [...c.entries, ...added] }));
    } catch (e) {
      setChat((c) => ({ ...c, entries: [...c.entries, { kind: "error", text: errorText(e) }] }));
    } finally {
      setBusy(false);
    }
  }

  // 3. A card: Confirm sends the prepared call as the user; the outcome goes into the history so the model knows.
  function updateEntry(index: number, entry: Entry, note: string) {
    setChat((c) => ({
      history: [...c.history, { role: "user", content: note }],
      entries: c.entries.map((e, i) => (i === index ? entry : e)),
    }));
  }

  async function confirm(index: number, card: Card) {
    try {
      await sendCard(card);
      updateEntry(index, { kind: "card", card, state: "done" }, `(I confirmed: ${card.title}. It was sent.)`);
      await queryClient.invalidateQueries();
    } catch (e) {
      updateEntry(index, { kind: "card", card, state: "failed", note: errorText(e) }, `(I confirmed: ${card.title}. KubeBound refused it: ${errorText(e)})`);
    }
  }

  function cancel(index: number, card: Card) {
    updateEntry(index, { kind: "card", card, state: "cancelled" }, `(I cancelled: ${card.title}.)`);
  }

  function answerQuestion(index: number, option: string) {
    setChat((c) => ({ ...c, entries: c.entries.map((e, i) => (i === index && e.kind === "question" ? { ...e, answered: true } : e)) }));
    void ask(option);
  }

  function clear() {
    setChat({ history: [], entries: [] });
  }

  return (
    <Drawer opened={opened} onClose={onClose} position="right" size="md" title={<Text fw={600}>AI Assistant</Text>} scrollAreaComponent={ScrollArea.Autosize} transitionProps={{ onEntered: toBottom }}>
      <Stack gap="sm">
        <Text size="xs" c="dimmed">
          Works with your rights: it can look up and prepare anything you may do yourself. Nothing changes until you press Confirm on a card; red cards delete or remove something. Answers can be wrong.
        </Text>
        {chat.entries.length === 0 && (
          <Stack gap={6}>
            {[...STARTERS, ...(author ? AUTHOR_STARTERS : [])].map((s) => (
              <Button key={s} variant="light" size="xs" justify="flex-start" onClick={() => void ask(s)}>{s}</Button>
            ))}
          </Stack>
        )}
        {chat.entries.map((entry, i) => <EntryView key={i} entry={entry} onConfirm={() => entry.kind === "card" && void confirm(i, entry.card)}
          onCancel={() => entry.kind === "card" && cancel(i, entry.card)} onOption={(o) => answerQuestion(i, o)} onLink={onClose} />)}
        {busy && <Group gap="xs"><Loader size="xs" /><Text size="sm" c="dimmed">Thinking…</Text></Group>}
        <Textarea
          aria-label="Ask the assistant"
          placeholder="Ask about the catalog, your apps or requests…"
          autosize minRows={2} maxRows={6}
          value={text}
          onChange={(e) => setText(e.currentTarget.value)}
          onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); void ask(text); } }}
          disabled={busy}
        />
        <Group justify="space-between">
          <Button variant="subtle" size="xs" color="gray" onClick={clear} disabled={busy || chat.entries.length === 0}>New chat</Button>
          <Button size="xs" onClick={() => void ask(text)} loading={busy} disabled={!text.trim()}>Send</Button>
        </Group>
        <div ref={bottom} />
      </Stack>
    </Drawer>
  );
}

function EntryView({ entry, onConfirm, onCancel, onOption, onLink }: { entry: Entry; onConfirm: () => void; onCancel: () => void; onOption: (o: string) => void; onLink: () => void }) {
  const [sending, setSending] = useState(false);
  const [showDetails, setShowDetails] = useState(false);
  switch (entry.kind) {
    case "user":
      return <Paper p="xs" radius="md" bg="var(--mantine-color-blue-light)" ml="xl"><Text size="sm" style={{ whiteSpace: "pre-wrap" }}>{entry.text}</Text></Paper>;
    case "answer":
      return <Box><AnswerText text={entry.text} onLink={onLink} /></Box>;
    case "error":
      return <Alert color="red" p="xs"><Text size="sm">{entry.text}</Text></Alert>;
    case "question":
      return (
        <Paper withBorder p="xs" radius="md">
          <Text size="sm" mb={6}>{entry.question.text}</Text>
          <Group gap={6}>{entry.question.options.map((o) => <Button key={o} size="xs" variant="light" disabled={entry.answered} onClick={() => onOption(o)}>{o}</Button>)}</Group>
        </Paper>
      );
    case "card": {
      const { card } = entry;
      return (
        <Paper withBorder p="sm" radius="md" style={{ borderColor: card.danger ? "var(--mantine-color-red-5)" : undefined }}>
          <Text size="sm" fw={600}>{card.title}</Text>
          {(card.lines ?? []).map((l) => (l.startsWith("Warning:")
            ? <Text key={l} size="xs" c="red" fw={600}>{l}</Text>
            : <Text key={l} size="xs" c="dimmed">{l}</Text>))}
          {card.details && (
            <>
              <Button size="compact-xs" variant="subtle" mt={4} onClick={() => setShowDetails((v) => !v)}>{showDetails ? "Hide details" : "Show details"}</Button>
              <Collapse in={showDetails}>
                <Code block mt={4} style={{ maxHeight: 300, overflow: "auto", fontSize: 11 }}>{card.details}</Code>
              </Collapse>
            </>
          )}
          {entry.state === "open" ? (
            <Group gap="xs" mt="xs">
              <Button size="xs" color={card.danger ? "red" : undefined} loading={sending} onClick={() => { setSending(true); onConfirm(); }}>Confirm</Button>
              <Button size="xs" variant="default" disabled={sending} onClick={onCancel}>Cancel</Button>
            </Group>
          ) : (
            <Badge mt="xs" variant="light" color={{ done: "green", cancelled: "gray", failed: "red", open: "blue" }[entry.state]}>
              {{ done: "Sent", cancelled: "Cancelled", failed: "Refused", open: "" }[entry.state]}
            </Badge>
          )}
          {entry.note && <Text size="xs" c="red" mt={4}>{entry.note}</Text>}
        </Paper>
      );
    }
  }
}

// Model text as Markdown. Only links inside KubeBound (starting with "/") become links; anything else stays text.
function AnswerText({ text, onLink }: { text: string; onLink: () => void }) {
  return (
    <TypographyStylesProvider fz="sm">
      <Markdown remarkPlugins={[remarkGfm]} skipHtml components={{
        a: ({ href, children }) => (href && href.startsWith("/") && !href.startsWith("//")
          ? <Link to={href} onClick={onLink}>{children}</Link>
          : <span>{children}</span>),
        img: () => null,
      }}>{text}</Markdown>
    </TypographyStylesProvider>
  );
}
