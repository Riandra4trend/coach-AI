"use client";

import Link from "next/link";
import { useRef, useState } from "react";
import { api, dateTime, orgPath, useAction, useResource } from "../../lib/api";
import type { Citation, Items, KnowledgeDocument } from "../../lib/types";
import { useWorkspace } from "../../components/session";
import { Badge, Empty, ErrorNotice, Loading, PageHeading } from "../../components/ui";

function statusTone(status: string) {
  if (status === "PROCESSED") return "green";
  if (status === "FAILED" || status === "OCR_REQUIRED") return "red";
  if (status === "QUEUED" || status === "PROCESSING" || status === "KEYWORD_ONLY") return "amber";
  return "";
}

export default function KnowledgePage() {
  const { organizationId } = useWorkspace();
  const form = useRef<HTMLFormElement | null>(null);
  const [uploadError, setUploadError] = useState<unknown>(null);
  const [uploading, setUploading] = useState(false);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<{ items: Citation[]; mode: string } | null>(null);

  // Processing runs in the background worker, so the list refreshes while documents index.
  const documents = useResource<Items<KnowledgeDocument> & { indexing_available: boolean }>(
    organizationId ? orgPath(organizationId, "/knowledge/documents") : null, 5000);
  const search = useAction(async (value: string) =>
    api<{ items: Citation[]; mode: string }>(orgPath(organizationId, "/knowledge/search"), { method: "POST", body: { query: value } }));
  const reindex = useAction(async (id: string) =>
    api(orgPath(organizationId, `/knowledge/documents/${id}/reindex`), { method: "POST", body: {} }));
  const remove = useAction(async (id: string) =>
    api(orgPath(organizationId, `/knowledge/documents/${id}`), { method: "DELETE" }));

  return (
    <>
      <PageHeading
        title="Knowledge base"
        description="Coaching documents this academy can cite. Global library documents are read-only and shared by the platform."
      />

      {documents.data && !documents.data.indexing_available && (
        <p className="notice warning">
          Vector indexing is unavailable: it needs GEMINI_API_KEY and a reachable Chroma service. The background worker
          still indexes documents for keyword search; re-index them once both are configured to add semantic search.
        </p>
      )}

      <section className="card">
        <h2>Upload a document</h2>
        <p className="muted small">PDF, DOCX, TXT, Markdown or HTML, up to 20 MB. Scanned PDFs without a text layer are reported as needing OCR.</p>
        <form
          ref={form}
          className="form-stack"
          style={{ marginTop: 10 }}
          onSubmit={async (event) => {
            event.preventDefault();
            setUploadError(null);
            setUploading(true);
            try {
              const data = new FormData(event.currentTarget);
              await api(orgPath(organizationId, "/knowledge/documents"), { method: "POST", body: data });
              form.current?.reset();
              void documents.refetch();
            } catch (failure) {
              setUploadError(failure);
            } finally {
              setUploading(false);
            }
          }}
        >
          <div className="form-grid">
            <div className="field">
              <label htmlFor="document-file">File</label>
              <input id="document-file" name="file" type="file" required accept=".pdf,.docx,.txt,.md,.html,.htm" />
            </div>
            <div className="field">
              <label htmlFor="document-title">Title</label>
              <input id="document-title" name="title" placeholder="Defaults to the file name" />
            </div>
            <div className="field">
              <label htmlFor="document-source">Source</label>
              <input id="document-source" name="source" placeholder="Publisher or origin, for example the federation" />
            </div>
          </div>
          <ErrorNotice error={uploadError} />
          <div className="actions"><button className="button" type="submit" disabled={uploading}>{uploading ? "Uploading…" : "Upload document"}</button></div>
        </form>
      </section>

      <section className="card">
        <h2>Test retrieval</h2>
        <p className="muted small">Run the same search the assistant uses, and see exactly which excerpts it would receive.</p>
        <form
          className="row"
          style={{ marginTop: 10 }}
          onSubmit={async (event) => {
            event.preventDefault();
            if (!query.trim()) return;
            setResults(await search.mutateAsync(query));
          }}
        >
          <input
            aria-label="Search the knowledge base"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="passing under pressure U12"
            style={{ maxWidth: 420 }}
          />
          <button className="button" type="submit" disabled={search.isPending || !query.trim()}>{search.isPending ? "Searching…" : "Search"}</button>
        </form>
        <ErrorNotice error={search.error} />
        {results && (
          <div className="stack" style={{ marginTop: 12 }}>
            <p className="muted small">Retrieval mode: {results.mode === "hybrid" ? "vector plus keyword" : "keyword only"} · {results.items.length} results</p>
            {results.items.length === 0 && <p className="muted small">Nothing in the library matches this query.</p>}
            {results.items.map((citation) => (
              <div className="source" key={citation.id}>
                <h4>{citation.title}{citation.section && ` · ${citation.section}`} (page {citation.page}) · {citation.scope === "GLOBAL" ? "global library" : "this academy"}</h4>
                <p className="excerpt">{citation.excerpt}</p>
                <p className="muted small">Fusion score {citation.score.toFixed(4)} · chunk {citation.id}</p>
              </div>
            ))}
          </div>
        )}
      </section>

      <section>
        <h2>Documents</h2>
        {documents.isLoading && <Loading label="Loading documents…" />}
        <ErrorNotice error={documents.error} />
        {documents.data && (documents.data.items.length === 0 ? (
          <Empty title="No documents yet"><p>Upload your curriculum, coaching manual or methodology so the assistant can cite it.</p></Empty>
        ) : (
          <div className="table-wrap" style={{ marginTop: 10 }}>
            <table>
              <thead><tr><th>Document</th><th>Scope</th><th>Status</th><th>Chunks</th><th>Added</th><th></th></tr></thead>
              <tbody>
                {documents.data.items.map((document) => (
                  <tr key={document.id}>
                    <td>
                      <Link href={`/knowledge/${document.id}`}>{document.title}</Link>
                      <div className="muted small">{document.filename}{document.source && ` · ${document.source}`}</div>
                      {/* A keyword-only document works; its note explains when vectors follow. */}
                      {document.error && <div className={document.status === "KEYWORD_ONLY" ? "muted small" : "field-error"}>{document.error}</div>}
                    </td>
                    <td className="small">{document.scope === "GLOBAL" ? "Global" : "Academy"}</td>
                    <td><span className={`badge ${statusTone(document.status)}`}>{document.status}</span></td>
                    <td className="small">{document.chunk_count}</td>
                    <td className="small">{dateTime(document.created_at)}</td>
                    <td>
                      {document.scope === "ORGANIZATION" ? (
                        <div className="actions">
                          <button className="button secondary small" type="button" disabled={reindex.isPending} onClick={() => reindex.mutate(document.id)}>Re-index</button>
                          <button className="button danger secondary small" type="button" disabled={remove.isPending} onClick={() => remove.mutate(document.id)}>Delete</button>
                        </div>
                      ) : <Badge>Read only</Badge>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}
        <ErrorNotice error={reindex.error || remove.error} />
      </section>
    </>
  );
}
