import { Alert, Anchor, Code, Text } from "@mantine/core";
import { useState } from "react";
import { explainProblem } from "../explain";

// What's wrong in plain words and what to do next; the raw Kubernetes reason
// stays one click away for people who want it.
export function ProblemBanner({ reason, details }: { reason?: string; details?: string }) {
  const [open, setOpen] = useState(false);
  const e = explainProblem(reason);
  const raw = [reason, details].filter(Boolean).join(" — ");
  return (
    <Alert color="red" mb="md" title={e.title} role="alert">
      <Text size="sm">{e.next}</Text>
      {raw && (
        <>
          <Anchor component="button" type="button" size="sm" mt={4} onClick={() => setOpen(!open)} aria-expanded={open}>
            {open ? "Hide details" : "Show details"}
          </Anchor>
          {open && <Code block mt={4}>{raw}</Code>}
        </>
      )}
    </Alert>
  );
}
