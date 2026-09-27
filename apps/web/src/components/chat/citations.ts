import type { Citation } from "../../lib/types";

// The assistant cites knowledge chunks as [source:<id>]. Answers stored before that convention
// also contain [source_id: <id>], [source_id=<id>], (source_id: <id>), a bare source_id=<id> and
// lists such as [source_id: a, source_id: b] or [source:a, b], sometimes with the id shortened to
// its first eight characters or wrapped in emphasis. Every variant becomes a numbered token here;
// the Markdown renderer turns the tokens into superscript links.

const key = String.raw`source(?:_id)?\s*[:=]\s*`;
const id = String.raw`[\w-]+`;
const bracketed = String.raw`[\[(]\s*${key}${id}(?:\s*[,;]\s*(?:${key})?${id})*\s*[\])]`;
const bare = String.raw`\bsource_id\s*[:=]\s*${id}`;
// An asterisk or underscore on each side ("*source_id=0cf8c26f*") is emphasis around the marker.
const marker = new RegExp(String.raw`([ \t]*)([*_]{0,2})(${bracketed}|${bare})([*_]{0,2})`, "gi");
/** A chunk id, or the first eight or more characters of one. "(Source: UEFA)" is not a marker. */
const idLike = /^[0-9a-f]{8}[0-9a-f-]*$/;

// The start of a marker still being streamed: "[", "[sour", "[source_id: a1db", "(source:a, sou".
const keyPrefix = String.raw`(?:source(?:_id)?\s*[:=]?|s(?:o(?:u(?:r(?:c(?:e(?:_(?:i(?:d)?)?)?)?)?)?)?)?)`;
const partialBracket = new RegExp(String.raw`[\[(]\s*(?:${key}[\w\s,;:=-]*|${keyPrefix})?$`, "i");
const partialBare = new RegExp(String.raw`\bsource_(?:i(?:d)?)?\s*(?:[:=]\s*)?$`, "i");

/** Unicode brackets (punctuation, like "[" and "]") that no answer contains, so they cannot collide. */
export const tokenPattern = /⁅(\d+)⁆/g;
const token = (number: number) => `⁅${number}⁆`;

// A marker right after a list bullet, heading hash or quote keeps its leading space, or removing
// it would turn "- [source:x] text" into "-⁅1⁆ text" and break the list.
const lineStart = /^\s*(?:[-*+>]|#{1,6}|\d{1,9}[.)])?\s*$/;
// A token right after a bare URL would become part of GFM's autolink, so a space stays between them.
const autolinkEnd = /(?:https?:\/\/|www\.)[^\s<]*$/i;

function idsOf(text: string): string[] {
  return text.replace(/^[[(]|[\])]$/g, "").split(/[,;]/)
    .map((part) => part.trim().replace(/^source(?:_id)?\s*[:=]\s*/i, "").trim().toLowerCase())
    .filter(Boolean);
}

/**
 * Replaces citation markers with tokens numbered by the source's 1-based position in `sources`.
 * An id shortened to a unique prefix of a source's id cites that source; markers for other ids are
 * removed. While `streaming`, a marker that has only partly arrived at the end of the text is
 * hidden until it is complete.
 */
export function numberCitations(content: string, sources: Citation[], streaming = false): string {
  const positions = new Map(sources.map((source, index) => [source.id.toLowerCase(), index + 1]));
  const lookup = (value: string): number | undefined => {
    const exact = positions.get(value);
    if (exact !== undefined || !idLike.test(value)) return exact;
    // A shortened id cites the one source it starts, and nothing when it is ambiguous.
    const matches = [...positions.keys()].filter((known) => known.startsWith(value));
    return matches.length === 1 ? positions.get(matches[0]) : undefined;
  };
  let text = content.replace(/[⁅⁆]/g, "");
  if (streaming) {
    const cut = partialBracket.exec(text) ?? partialBare.exec(text);
    if (cut) text = text.slice(0, cut.index);
  }
  return text.replace(marker, (match: string, space: string, open: string, found: string, close: string, offset: number, whole: string) => {
    const ids = idsOf(found);
    // Ordinary text such as "(Source: UEFA)" or "(source: FIFA, 2019)" stays as written.
    if (!ids.every((value) => positions.has(value) || idLike.test(value))) return match;
    const numbers = [...new Set(ids.map(lookup).filter((value): value is number => value !== undefined))];
    const before = whole.slice(whole.lastIndexOf("\n", offset - 1) + 1, offset);
    const separator = lineStart.test(before) ? space : autolinkEnd.test(before) ? " " : "";
    // Emphasis around the marker alone goes with it, or a removed marker would leave a literal
    // "**"; a lone asterisk or underscore belongs to the text next to it.
    const wrapped = open !== "" && open === close;
    return separator + (wrapped ? "" : open) + numbers.map(token).join("") + (wrapped ? "" : close);
  });
}
