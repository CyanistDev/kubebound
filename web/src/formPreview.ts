// The form creator's live preview keeps up with the form being edited.

type Values = Record<string, unknown>;

/**
 * New preview answers after the form changed: a field whose default changed
 * shows the new default, other answers stay as the author typed them, and
 * fields that left the form drop out.
 */
export function followDefaults(answers: Values, oldDefaults: Values, newDefaults: Values): Values {
  const next: Values = {};
  for (const [name, value] of Object.entries(newDefaults)) {
    const defaultChanged = JSON.stringify(oldDefaults[name]) !== JSON.stringify(value);
    next[name] = defaultChanged || !(name in answers) ? value : answers[name];
  }
  return next;
}
