// Browser-side evaluation of a field's showIf condition, so fields appear and
// disappear while the user types. It mirrors the server's expression syntax
// (internal/placeholder/expr.go) for conditions: var.x, literals, lists,
// ==, !=, <, <=, >, >=, in, and, or, not, ( ), isset(...).
// The server decides in the end; if parsing fails here the field is shown.

type Value = unknown;
type Token = { kind: "ident" | "number" | "string" | "symbol" | "eof"; text: string };

function tokenize(src: string): Token[] {
  const tokens: Token[] = [];
  let i = 0;
  while (i < src.length) {
    const c = src[i];
    if (c === " " || c === "\t") { i++; continue; }
    if (/[A-Za-z_]/.test(c)) {
      let j = i;
      while (j < src.length && /[A-Za-z0-9_]/.test(src[j])) j++;
      tokens.push({ kind: "ident", text: src.slice(i, j) }); i = j; continue;
    }
    if (/[0-9]/.test(c)) {
      let j = i;
      while (j < src.length && /[0-9]/.test(src[j])) j++;
      tokens.push({ kind: "number", text: src.slice(i, j) }); i = j; continue;
    }
    if (c === '"' || c === "'") {
      let j = i + 1, text = "";
      while (j < src.length && src[j] !== c) {
        if (src[j] === "\\" && c === '"') j++;
        text += src[j]; j++;
      }
      if (j >= src.length) throw new Error("string is not closed");
      tokens.push({ kind: "string", text }); i = j + 1; continue;
    }
    const symbol = ["==", "!=", "<=", ">=", "<", ">", ".", "(", ")", "[", "]", ","].find((s) => src.startsWith(s, i));
    if (!symbol) throw new Error(`unexpected ${c}`);
    tokens.push({ kind: "symbol", text: symbol }); i += symbol.length;
  }
  tokens.push({ kind: "eof", text: "" });
  return tokens;
}

function isEmpty(v: Value): boolean {
  return v === null || v === undefined || v === "" || (Array.isArray(v) && v.length === 0);
}

function truthy(v: Value): boolean {
  if (typeof v === "boolean") return v;
  if (typeof v === "number") return v !== 0;
  return !isEmpty(v);
}

function equal(a: Value, b: Value): boolean {
  if (isEmpty(a) || isEmpty(b)) return isEmpty(a) && isEmpty(b);
  return String(a) === String(b);
}

class Parser {
  private pos = 0;
  constructor(private tokens: Token[], private vars: Record<string, Value>) {}

  private peek() { return this.tokens[this.pos]; }
  private next() { return this.tokens[this.pos++]; }
  private accept(text: string) {
    const t = this.peek();
    if ((t.kind === "symbol" || t.kind === "ident") && t.text === text) { this.pos++; return true; }
    return false;
  }

  parse(): Value {
    const v = this.or();
    if (this.peek().kind !== "eof") throw new Error("unexpected " + this.peek().text);
    return v;
  }
  private or(): Value {
    let left = this.and();
    while (this.accept("or")) { const right = this.and(); left = truthy(left) || truthy(right); }
    return left;
  }
  private and(): Value {
    let left = this.not();
    while (this.accept("and")) { const right = this.not(); left = truthy(left) && truthy(right); }
    return left;
  }
  private not(): Value {
    if (this.accept("not")) return !truthy(this.not());
    return this.compare();
  }
  private compare(): Value {
    const left = this.primary();
    for (const op of ["==", "!=", "<=", ">=", "<", ">", "in"]) {
      if (!this.accept(op)) continue;
      const right = this.primary();
      switch (op) {
        case "==": return equal(left, right);
        case "!=": return !equal(left, right);
        case "in": return Array.isArray(right) ? right.some((x) => equal(x, left)) : String(right ?? "").includes(String(left));
        case "<": return Number(left) < Number(right);
        case "<=": return Number(left) <= Number(right);
        case ">": return Number(left) > Number(right);
        default: return Number(left) >= Number(right);
      }
    }
    return left;
  }
  private primary(): Value {
    const t = this.next();
    if (t.kind === "string") return t.text;
    if (t.kind === "number") return Number(t.text);
    if (t.kind === "symbol" && t.text === "(") { const v = this.or(); this.accept(")"); return v; }
    if (t.kind === "symbol" && t.text === "[") {
      const items: Value[] = [];
      if (this.accept("]")) return items;
      do { items.push(this.or()); } while (this.accept(","));
      this.accept("]");
      return items;
    }
    if (t.kind === "ident") {
      if (t.text === "true") return true;
      if (t.text === "false") return false;
      if (t.text === "isset" && this.accept("(")) { const v = this.or(); this.accept(")"); return !isEmpty(v); }
      if (t.text === "var" && this.accept(".")) return this.vars[this.next().text];
    }
    throw new Error("unexpected " + t.text);
  }
}

/** Returns whether a field with this showIf is visible for the current values. */
export function isVisible(showIf: string | undefined, vars: Record<string, Value>): boolean {
  if (!showIf) return true;
  try {
    return truthy(new Parser(tokenize(showIf), vars).parse());
  } catch {
    return true;
  }
}
