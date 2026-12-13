// Longest names and descriptions, as the server checks them (internal/catalog CheckLength).
import { Text } from "@mantine/core";
import type { ReactNode } from "react";

/** Names used in Kubernetes and URLs: templates, catalog items, apps, usernames, API keys. */
export const KEY_NAME_MAX = 63;
/** Display names and other names people read: clusters, users, lifecycle rules, groups. */
export const NAME_MAX = 64;
/** Cluster names (internal/cluster ValidName). */
export const CLUSTER_NAME_MAX = 41;
/** Descriptions and notes. */
export const DESCRIPTION_MAX = 500;

/** Characters as the server counts them (an emoji is one). */
export const charCount = (value?: string) => [...(value ?? "")].length;

/**
 * Props for a TextInput or Textarea with a length limit: typing stops at the limit, and while there is text a small
 * "12 / 64" shows under the box (help text above it stays where it is).
 */
export function limitProps(value: string | undefined, max: number) {
  const count = charCount(value);
  return {
    maxLength: max,
    inputContainer: (input: ReactNode) => (
      <>
        {input}
        {count > 0 && (
          <Text size="xs" mt={2} c={count >= max ? "orange" : "dimmed"} aria-live="polite">{count} / {max}</Text>
        )}
      </>
    ),
  };
}
