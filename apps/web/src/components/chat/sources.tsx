"use client";

import Link from "next/link";
import type { Citation } from "../../lib/types";
import styles from "./chat.module.css";

/** The knowledge an answer drew on, numbered like the [n] links in the answer. */
export function SourceList({ sources }: { sources: Citation[] }) {
  if (!sources.length) return null;
  return (
    <details className={styles.sources}>
      <summary>View sources ({sources.length})</summary>
      <ol className={styles.sourceList}>
        {sources.map((source, index) => (
          <li key={source.id} className={`source ${styles.sourceItem}`}>
            <span className={styles.sourceNumber} aria-hidden="true">[{index + 1}]</span>
            <div className={styles.sourceBody}>
              <h4>
                <Link href={`/knowledge/${encodeURIComponent(source.document_id)}`}>{source.title}</Link>
                {source.section && <span className={styles.sourceMeta}> · {source.section}</span>}
                {source.page > 0 && <span className={styles.sourceMeta}> · page {source.page}</span>}
              </h4>
              {source.excerpt && <p className="excerpt">{source.excerpt}</p>}
            </div>
          </li>
        ))}
      </ol>
    </details>
  );
}
