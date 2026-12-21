import { HighlightStyle, syntaxHighlighting, type LanguageSupport } from "@codemirror/language";
import { tags as t } from "@lezer/highlight";

/**
 * Syntax highlighting for the file editor (UAT A-04, issue #1077): a language by file name, loaded on demand so a
 * grammar is only fetched when a file of its kind opens, and colors from the app's `--syntax-*` tokens (index.css,
 * the same set the diff uses and syntax-contrast.test.ts holds to AA in light and dark), so the editor follows the
 * theme without re-creating the view.
 */

type Loader = () => Promise<LanguageSupport>;

const go: Loader = () => import("@codemirror/lang-go").then((m) => m.go());
const js = (opts: { typescript?: boolean; jsx?: boolean }): Loader => () =>
  import("@codemirror/lang-javascript").then((m) => m.javascript(opts));
const json: Loader = () => import("@codemirror/lang-json").then((m) => m.json());
const markdown: Loader = () => import("@codemirror/lang-markdown").then((m) => m.markdown());
const python: Loader = () => import("@codemirror/lang-python").then((m) => m.python());
const yaml: Loader = () => import("@codemirror/lang-yaml").then((m) => m.yaml());
const css: Loader = () => import("@codemirror/lang-css").then((m) => m.css());
const html: Loader = () => import("@codemirror/lang-html").then((m) => m.html());
const rust: Loader = () => import("@codemirror/lang-rust").then((m) => m.rust());

const BY_EXTENSION: Record<string, Loader> = {
  go,
  js: js({}),
  mjs: js({}),
  cjs: js({}),
  jsx: js({ jsx: true }),
  ts: js({ typescript: true }),
  mts: js({ typescript: true }),
  cts: js({ typescript: true }),
  tsx: js({ typescript: true, jsx: true }),
  json,
  jsonc: json,
  md: markdown,
  markdown,
  py: python,
  yaml,
  yml: yaml,
  css,
  html,
  htm: html,
  rs: rust,
};

/** The language loader for a path, by its extension (case-insensitive); null for anything else, shown as plain text. */
export function languageLoaderFor(path: string): Loader | null {
  const base = path.split(/[\\/]/).pop() ?? "";
  const dot = base.lastIndexOf(".");
  if (dot <= 0) return null; // no extension, or a dotfile such as .gitignore
  return BY_EXTENSION[base.slice(dot + 1).toLowerCase()] ?? null;
}

/** Highlight colors from the theme's `--syntax-*` tokens; anything not listed keeps the editor's foreground. */
export const appHighlightStyle = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.operatorKeyword, t.definitionKeyword, t.moduleKeyword, t.modifier], color: "var(--syntax-keyword)" },
  { tag: [t.string, t.special(t.string), t.character], color: "var(--syntax-string)" },
  { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: "var(--syntax-comment)", fontStyle: "italic" },
  { tag: [t.number, t.integer, t.float, t.bool, t.null, t.atom], color: "var(--syntax-number)" },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.function(t.definition(t.variableName))], color: "var(--syntax-function)" },
  { tag: [t.typeName, t.className, t.namespace, t.definition(t.typeName)], color: "var(--syntax-type)" },
  { tag: [t.attributeName, t.propertyName, t.labelName], color: "var(--syntax-attr)" },
  { tag: [t.meta, t.processingInstruction, t.annotation, t.heading], color: "var(--syntax-meta)" },
  { tag: [t.regexp, t.escape], color: "var(--syntax-regexp)" },
  { tag: [t.tagName, t.self, t.special(t.variableName)], color: "var(--syntax-symbol)" },
  { tag: [t.standard(t.variableName), t.standard(t.typeName)], color: "var(--syntax-builtin)" },
  { tag: t.emphasis, fontStyle: "italic" },
  { tag: t.strong, fontWeight: "bold" },
  { tag: t.link, textDecoration: "underline" },
]);

/** The extension that applies appHighlightStyle; it wins over basicSetup's fallback style. */
export const appSyntaxHighlighting = syntaxHighlighting(appHighlightStyle);
