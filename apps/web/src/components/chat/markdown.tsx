"use client";

import Link from "next/link";
import { memo, useMemo, type ComponentProps } from "react";
import Markdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import type { Citation } from "../../lib/types";
import { numberCitations, tokenPattern } from "./citations";
import styles from "./chat.module.css";

// Answers are Markdown from the model. Raw HTML is never rendered (it stays visible as text), and
// links are limited to the web, email and pages of this app.

/** http(s), mailto, app-relative paths and in-page anchors; anything else loses its URL. */
export function safeUrl(url: string): string | null {
  const value = url.trim();
  if (/^(https?:\/\/|mailto:)/i.test(value)) return value;
  if (value.startsWith("/") && !value.startsWith("//") && !value.startsWith("/\\")) return value;
  if (value.startsWith("#")) return value;
  return null;
}

export function sourceLabel(source: Citation): string {
  return `${source.title}${source.section ? ` · ${source.section}` : ""}${source.page > 0 ? `, page ${source.page}` : ""}`;
}

// Minimal hast shapes, enough for the one tree walk below.
type HastNode = { type: string; value?: string; tagName?: string; properties?: Record<string, unknown>; children?: HastNode[] };

function citationNodes(value: string): HastNode[] {
  const nodes: HastNode[] = [];
  let last = 0;
  for (const match of value.matchAll(tokenPattern)) {
    if (match.index > last) nodes.push({ type: "text", value: value.slice(last, match.index) });
    nodes.push({ type: "element", tagName: "sup", properties: { dataCite: match[1] }, children: [{ type: "text", value: match[1] }] });
    last = match.index + match[0].length;
  }
  if (last < value.length) nodes.push({ type: "text", value: value.slice(last) });
  return nodes;
}

/**
 * Turns citation tokens into <sup data-cite> elements, and a literal <br> (models put them in
 * table cells) into a line break. Inside a link a citation is dropped: links cannot nest.
 */
function rehypeAnswer() {
  const walk = (node: HastNode, inLink: boolean) => {
    if (!node.children) return;
    node.children = node.children.flatMap((child): HastNode[] => {
      if (child.type === "raw" && /^<br\s*\/?>$/i.test((child.value ?? "").trim())) {
        return [{ type: "element", tagName: "br", properties: {}, children: [] }];
      }
      if (child.type === "text" && child.value?.includes("⁅")) {
        return inLink ? [{ ...child, value: child.value.replace(tokenPattern, "") }] : citationNodes(child.value);
      }
      walk(child, inLink || child.tagName === "a");
      return [child];
    });
  };
  return (tree: HastNode) => walk(tree, false);
}

const remarkPlugins = [remarkGfm];
const rehypePlugins = [rehypeAnswer];

function AnswerLink({ href, children, ...props }: ComponentProps<"a">) {
  if (!href) return <span>{children}</span>;
  if (href.startsWith("/")) return <Link {...props} href={href}>{children}</Link>;
  if (/^https?:/i.test(href)) {
    return (
      <a {...props} href={href} target="_blank" rel="noopener noreferrer">
        {children}<span className={styles.srOnly}> (opens in a new tab)</span>
      </a>
    );
  }
  return <a {...props} href={href}>{children}</a>;
}

function CitationRef({ number, source }: { number: number; source: Citation }) {
  const label = sourceLabel(source);
  return (
    <sup className={styles.cite}>
      <Link className={styles.citeLink} href={`/knowledge/${encodeURIComponent(source.document_id)}`} aria-label={`Source ${number}: ${label}`}>
        [{number}]
      </Link>
      <span className={styles.citeTip} aria-hidden="true">{label}</span>
    </sup>
  );
}

function answerComponents(sources: Citation[]): Components {
  return {
    a: ({ node, ...props }) => { void node; return <AnswerLink {...props} />; },
    sup: ({ node, ...props }) => {
      const cite = node?.properties?.dataCite;
      if (typeof cite !== "string") return <sup {...props} />;
      const source = sources[Number(cite) - 1];
      return source ? <CitationRef number={Number(cite)} source={source} /> : null;
    },
    table: ({ node, ...props }) => { void node; return <div className={styles.tableWrap}><table {...props} /></div>; },
    // Images would load from anywhere the model names; their description is enough in a chat.
    img: ({ alt }) => (alt ? <span className={styles.imageAlt}>{alt}</span> : null),
  };
}

const noSources: Citation[] = [];

/**
 * An assistant answer rendered as Markdown with its citations as numbered links. The number is
 * the source's position in this answer's source list, which "View sources" shows with the same
 * numbers. While `streaming`, a citation that has only partly arrived is hidden.
 */
export const AnswerMarkdown = memo(function AnswerMarkdown({ content, sources = noSources, streaming = false, className = "" }: {
  content: string; sources?: Citation[]; streaming?: boolean; className?: string;
}) {
  const text = useMemo(() => numberCitations(content, sources, streaming), [content, sources, streaming]);
  const components = useMemo(() => answerComponents(sources), [sources]);
  return (
    <div className={`${className} ${styles.markdown}`.trim()}>
      <Markdown remarkPlugins={remarkPlugins} rehypePlugins={rehypePlugins} components={components} urlTransform={safeUrl}>
        {text}
      </Markdown>
    </div>
  );
});
