import { Box, Group, Popover, Text, UnstyledButton } from "@mantine/core";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { HELP, helpLines, type HelpKey, type HelpLine } from "../help";

/** Help text: one line per point; several lines become a list, a leading "Label:" in bold, a first line without one
 *  stays a sentence above the list. */
export function HelpText({ text }: { text: string }) {
  const { intro, items } = helpLines(text);
  const line = (l: HelpLine) => (l.label ? <><b>{l.label}</b> {l.body}</> : l.body);
  if (items.length < 2 && !intro) return <Text size="sm">{line(items[0])}</Text>;
  return (
    <>
      {intro && <Text size="sm" mb={4}>{intro}</Text>}
      <Box component="ul" m={0} pl="md" fz="sm" style={{ display: "grid", gap: 4 }}>
        {items.map((l, i) => <li key={i}>{line(l)}</li>)}
      </Box>
    </>
  );
}

/** The ⓘ icon: hover, keyboard focus or a tap shows the explanation; a click outside or Escape closes it. Inside a form label a click does not focus the
 *  input. `topic` names what it explains (screen readers say "Help: <topic>"). */
export function Help({ id, topic }: { id: HelpKey; topic: string }) {
  const [opened, setOpened] = useState(false);
  return (
    <Popover opened={opened} onClose={() => setOpened(false)} position="bottom-start" withArrow shadow="md" width={340} offset={6}>
      <Popover.Target>
        <UnstyledButton
          className="kb-help"
          aria-label={`Help: ${topic}`}
          aria-expanded={opened}
          onMouseEnter={() => setOpened(true)}
          onMouseLeave={() => setOpened(false)}
          onFocus={() => setOpened(true)}
          onBlur={() => setOpened(false)}
          // A tap fires the pointer events first, so a click only ever opens (a toggle would close it again); a click
          // outside, Escape, leaving or blur close it.
          onClick={(e) => { e.preventDefault(); e.stopPropagation(); setOpened(true); }}
        >
          ⓘ
        </UnstyledButton>
      </Popover.Target>
      <Popover.Dropdown maw="calc(100vw - 16px)" role="note">
        <HelpText text={HELP[id]} />
      </Popover.Dropdown>
    </Popover>
  );
}

/** A form label with its ⓘ, for Mantine inputs: label={withHelp("Pod security", "podSecurity")}. */
export function withHelp(label: string, id: HelpKey): ReactNode {
  return <LabelWithHelp label={label} id={id} />;
}

function LabelWithHelp({ label, id }: { label: string; id: HelpKey }) {
  const ref = useRef<HTMLDivElement>(null);
  // Inside a <label>, the icon's name would become part of the input's name ("Issuer URL Help: Issuer URL"); naming
  // the label itself keeps the input's name to its label text.
  useEffect(() => {
    ref.current?.closest("label")?.setAttribute("aria-label", label);
  }, [label]);
  return (
    <Group ref={ref} component="span" gap={4} wrap="nowrap" style={{ display: "inline-flex" }}>
      {label}<Help id={id} topic={label} />
    </Group>
  );
}
