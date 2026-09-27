"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { dateTime, orgPath, useResource } from "../../../lib/api";
import type { KnowledgeDocument } from "../../../lib/types";
import { useWorkspace } from "../../../components/session";
import { Badge, Empty, ErrorNotice, Loading, PageHeading } from "../../../components/ui";

export default function DocumentPage() {
  const params = useParams<{ id: string }>();
  const { organizationId } = useWorkspace();
  const document = useResource<KnowledgeDocument>(organizationId ? orgPath(organizationId, `/knowledge/documents/${params.id}`) : null);

  if (document.isLoading) return <Loading label="Loading document…" />;
  if (document.error) return (
    <>
      <PageHeading title="Document" />
      <ErrorNotice error={document.error} />
      <p><Link className="button secondary" href="/knowledge">Back to knowledge base</Link></p>
    </>
  );
  if (!document.data) return null;

  return (
    <>
      <PageHeading
        title={document.data.title}
        description={`${document.data.filename}${document.data.source ? ` · ${document.data.source}` : ""}`}
        actions={<><Badge>{document.data.status}</Badge><Link className="button secondary" href="/knowledge">Back</Link></>}
      />
      {document.data.error && <p className="notice error">{document.data.error}</p>}
      <section className="grid metrics">
        <div className="metric"><div className="value">{document.data.chunk_count}</div><div className="label">Indexed chunks</div></div>
        <div className="metric"><div className="value">{document.data.active_version}</div><div className="label">Active version</div></div>
        <div className="metric"><div className="value">{document.data.scope === "GLOBAL" ? "Global" : "Academy"}</div><div className="label">Visibility</div></div>
        <div className="metric"><div className="value small">{dateTime(document.data.created_at)}</div><div className="label">Uploaded</div></div>
      </section>

      <section>
        <h2>Chunks</h2>
        <p className="muted small">These excerpts are exactly what the assistant can retrieve and cite from this document.</p>
        {(document.data.chunks ?? []).length === 0 ? (
          <Empty title="No indexed chunks">
            <p>This document has not finished processing, or its text could not be extracted.</p>
          </Empty>
        ) : (
          <div className="stack" style={{ marginTop: 10 }}>
            {(document.data.chunks ?? []).map((chunk) => (
              <article className="source" key={chunk.id}>
                <h4>Chunk {chunk.chunk_index + 1}{chunk.section && ` · ${chunk.section}`} · page {chunk.page}</h4>
                <p className="excerpt">{chunk.chunk_text}</p>
              </article>
            ))}
          </div>
        )}
      </section>
    </>
  );
}
