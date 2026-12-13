import { Alert, Button, Code, Stack } from "@mantine/core";
import { Component, type ReactNode } from "react";
import { isStaleBuildError } from "../staleBuild";

// Catches an error while a page renders, so the menu stays usable instead of a blank screen.
// Layout gives it a key per page (opening another page starts it fresh) and the path as resetKey: a path change
// inside one page (Docs: /docs/a -> /docs/b) keeps the page mounted but clears a shown error.
export class PageErrorBoundary extends Component<{ children: ReactNode; resetKey: string }, { error: Error | null }> {
  state = { error: null as Error | null };

  componentDidUpdate(previous: { resetKey: string }) {
    if (previous.resetKey !== this.props.resetKey && this.state.error) this.setState({ error: null });
  }

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    if (!this.state.error) return this.props.children;
    // A page file of the previous build that would not load even after one automatic reload: "Try again" cannot
    // help (the failed load is remembered), only a fresh page can.
    if (isStaleBuildError(this.state.error)) {
      return (
        <Alert color="yellow" title="KubeBound was updated" mt="md">
          <Stack gap="xs" align="flex-start">
            Reload the page to continue.
            <Button size="xs" variant="light" onClick={() => window.location.reload()}>Reload</Button>
          </Stack>
        </Alert>
      );
    }
    return (
      <Alert color="red" title="This page could not be shown" mt="md">
        <Stack gap="xs" align="flex-start">
          <Code block>{this.state.error.message}</Code>
          <Button size="xs" variant="light" onClick={() => this.setState({ error: null })}>Try again</Button>
        </Stack>
      </Alert>
    );
  }
}
