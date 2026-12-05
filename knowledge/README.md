# Global coaching library

This folder holds the curated library of official football coaching publications, such as
grassroots manuals, national playing philosophies, age-appropriate game formats, and player-welfare
guidance. The assistant searches these documents alongside each academy's own documents when a
coach asks for a session or a curriculum.

Imported documents are **global**: every organization can read and cite them, and no organization
can change or delete them. Row-level security lets only the platform administration path write
rows without an organization, and only the `knowledge-import` command takes that path. No HTTP
endpoint creates, re-indexes or deletes global documents. In the knowledge base and in citations,
they appear with `scope: "GLOBAL"`.

```
knowledge/
├── README.md              this file
├── manifest.json          the catalogue: one entry per original, with its provenance (committed)
├── manifest.schema.json   JSON Schema for manifest.json
└── library/               the downloaded originals, git-ignored, re-fetchable from the manifest
    └── <publisher>/<id>.<ext>
```

## Adding documents: scan, then import

The quickest route needs no hand-written manifest entry:

1. Copy the file into `library/<publisher>/`, for example `library/fifa/fifa-grassroots-manual.pdf`.
   PDF, DOCX, HTML, TXT and MD are indexed; a descriptive file name becomes the title when the
   file carries no usable title of its own. Anything else is reported as unsupported.
2. Catalogue it: `docker compose run --rm knowledge-import -scan` (add `-dry-run` to only report).
3. Import it: `docker compose run --rm knowledge-import -actor-email you@example.com`.

The `knowledge` service is a Compose tool (profile `tools`) built from the API image, so it has
Poppler for PDFs and reaches the database and object storage on the Compose network. The worker
then indexes each document; watch the status on the Knowledge page. Without Docker, run
`go run ./cmd/knowledge-import -scan` from `services/api` with Poppler installed.

`-scan` reads every file with the worker's own extractor and records, for each new file: the id
(from the file name), the publisher (from the folder, using the list in
`services/api/cmd/knowledge-import/scan.go`), the checksum, size, format, page count, whether it
has a text layer, the title, the language, a year written in the file name (or the PDF creation
year), age groups found in the file name or title, and topics. It keeps every existing entry as
it is, refreshes the checksum of a file that changed (the next import indexes it as a new
version), follows a file that was renamed or moved (same bytes, same id), and reports files the
manifest lists but the library no longer has. PDFs without a text layer are catalogued with
`text_extractable: false` and skipped by the import until a searchable edition replaces them.

What the bytes cannot tell is never guessed: a scanned entry has an empty `source_url` (unless an
HTML page names its own canonical address), a `license_note` saying the terms were not recorded,
and a `verification` note saying the source was not verified. Complete those fields when the
source is known; an entry with a `source_url` can then be restored with `-fetch`.

## Legitimacy policy

The library is only useful if coaches can trust it, so every entry has to meet all of these rules:

- **Official publishers only.** This means world and continental governing bodies (FIFA, IFAB,
  UEFA, AFC and similar), national football associations and their youth and grassroots
  programmes, official youth-development publications of professional leagues, government sport
  and health agencies, and peer-reviewed open-access journals. Blogs, drill marketplaces,
  commercial course notes, and unattributed PDFs are excluded.
- **Publicly distributed by the publisher.** Each file must be downloaded from the publisher's own
  site or its official document host. The library excludes mirrors, third-party re-uploads,
  paywalled material, and anything marked internal or confidential.
- **Provenance is recorded, not assumed.** Each entry records the exact `source_url`, the
  `landing_url` of the page that links to the file, the `sha256` and size of the bytes, the
  `retrieved_at` date, and a `verification` note that says how the curator confirmed that the file
  is the publisher's own.
- **Internal reference only.** The originals are third-party copyrighted works. They are kept so
  the application can extract, search and cite short passages for coaches. Do not redistribute,
  re-host or publish the files. Coaches see short cited excerpts and the publisher's page, never a
  download of the original. `license_note` records the terms the publisher states.
- **Nothing changes silently.** If a publisher replaces a file, the checksum no longer matches and
  the import fails for that entry. A curator must review the new edition and record its checksum
  first.

## Manifest fields

`manifest.schema.json` is the formal definition. The importer also requires unique `id`, `file`
and `sha256` values across entries, a `year` no later than next year, and a `retrieved_at` date
that is not in the future.

| Field | Required | Meaning |
| --- | --- | --- |
| `version` | yes | Always `1` |
| `generated_at` | yes | When the manifest was produced (RFC 3339 timestamp or `YYYY-MM-DD`) |
| `documents[].id` | yes | Stable id, `lowercase-with-hyphens`, 3 to 100 characters. It identifies the publication across re-imports, so never reuse it for a different publication |
| `title` | yes | The publication's own title, at most 200 characters; shown in citations |
| `publisher` | yes | The issuing body; stored as the document author |
| `publisher_type` | yes | Upper-case constant, for example `WORLD_GOVERNING_BODY`, `CONFEDERATION`, `NATIONAL_ASSOCIATION`, `YOUTH_ASSOCIATION`, `LEAGUE`, `GOVERNMENT_AGENCY`, `OPEN_ACCESS_JOURNAL` |
| `year` | no | Publication year, or `null` when the publication is undated |
| `language` | yes | BCP 47 code of the text: `en`, `de`, `nl`, `da`, `id`, `pt-BR` and so on |
| `source_url` | yes | The exact `https://` URL the file was downloaded from; `-fetch` uses it. Empty when the source was not recorded, which `verification` must then say |
| `landing_url` | no | The publisher page that links the file; shown to coaches as the source |
| `file` | yes | Path relative to this folder, for example `library/fifa/fifa-grassroots-manual.pdf`. It uses forward slashes and has no empty, hidden, `.` or `..` segments |
| `format` | yes | `pdf`, `html`, `docx`, `txt` or `md`. It must match the file extension (`.htm` is accepted for `html`) |
| `sha256` | yes | Lowercase hex SHA-256 of the file |
| `bytes` | yes | File size, at most 100 MiB |
| `pages` | no | Page count, or `null` |
| `text_extractable` | yes | `false` for scans without a text layer. Such entries are skipped, because nothing in them can be searched |
| `age_groups` | yes | One or more of `U6`, `U8`, `U10`, `U12`, `U14`, `U16`, `U19`, `ADULT`, `ALL` |
| `topics` | yes | One or more short topic labels, such as `curriculum`, `small-sided games` or `injury prevention` |
| `summary` | yes | What a coach will find in the publication |
| `license_note` | yes | What the publisher permits, as far as it is stated |
| `notes` | no | Anything else a curator should know |
| `verification` | yes | How authenticity was confirmed |
| `retrieved_at` | yes | Download date, `YYYY-MM-DD` |

The importer stores `title`, `publisher` (as author), `year` and a source line
(`"<publisher> (<landing_url or source_url>)"`) on the document. The remaining fields are
catalogue metadata kept in this manifest for curation.

## Import, re-import and fetch

Run the command from `services/api` with the same environment as the worker:
`DATABASE_URL` (the `coach_app` role), `APP_ENV`/`PUBLIC_URL`, `INDEX_VERSION`, and the `S3_*`
settings. `compose.yaml` publishes PostgreSQL on the host at `127.0.0.1:55432`, not `5432`, so
point `DATABASE_URL` there when the database runs in Docker.

```bash
cd services/api
export $(grep -v '^#' ../../.env | xargs)          # or export the variables yourself
export DATABASE_URL="postgres://coach_app:$APP_DB_PASSWORD@127.0.0.1:55432/coach?sslmode=disable"  # Docker database

# Check every entry, its file, checksum and type, and report what an import would do.
go run ./cmd/knowledge-import -dry-run

# Download originals that are missing, keep them only if the sha256 matches, then import.
go run ./cmd/knowledge-import -actor-email you@example.com -fetch

# Import or re-import selected entries only.
go run ./cmd/knowledge-import -actor-email you@example.com -only <id>,<id>

# Queue indexing again for documents whose indexing FAILED (for example, after adding GEMINI_API_KEY).
go run ./cmd/knowledge-import -actor-email you@example.com -retry-failed
```

| Flag | Meaning |
| --- | --- |
| `-actor-email` | An existing user, recorded as the creator of imported documents. This user must have signed in once, or been created by `cmd/seed`. Required unless `-dry-run` |
| `-manifest` | Path to the manifest (default `../../knowledge/manifest.json`); `file` paths resolve relative to its folder |
| `-only` | Comma-separated ids; unknown ids stop the run |
| `-fetch` | Download missing files over HTTPS only. Downloads are capped at 100 MiB and time out after 5 minutes. A download is kept only when its sha256 and size match the manifest; otherwise nothing is written and the entry fails |
| `-dry-run` | Validate and report without downloading or writing anything. If the database is reachable, the report also says what an import would do |
| `-retry-failed` | For entries whose document has status `FAILED` or `KEYWORD_ONLY`, queue a new indexing version |
| `-scan` | Catalogue the files in `library/` into the manifest instead of importing (see above); with `-dry-run`, only report |

For each selected entry, the importer does the following:

1. Validates the entry.
2. Reads the file through the manifest folder, which neither a `..` path nor a symlink can escape.
3. Verifies the sha256 and size.
4. Checks the file type and signature with the same rules as coach uploads, but with a 100 MiB
   limit instead of 20 MiB.
5. Uploads the original to `global/documents/<id>/<sha256>/<filename>` in the configured bucket.
6. In one platform-administration transaction, writes the document row, its `document_versions`
   row and the `knowledge_ingest` job.

The worker (`go run ./cmd/worker`) then extracts and chunks the document, which makes it searchable
by keyword at once, and embeds and indexes it into the shared global collection. The status moves
from `QUEUED` through `PROCESSING` to `PROCESSED`, or to `FAILED` or `OCR_REQUIRED`. A document whose
chunks are stored but whose vectors are still missing shows `KEYWORD_ONLY`: `GEMINI_API_KEY` or
`CHROMA_URL` is not set, or an embedding quota refused it. The worker adds the vectors later, and when
the daily quota is used up it waits for the reset. Object storage is required on the worker, and PDF
extraction needs Poppler's `pdftotext`.

The command prints one line per entry and a summary:

| Outcome | When |
| --- | --- |
| `imported` | No live global document had this id; version 1 is queued |
| `new version` | The id exists with a different sha256. The document now points at the new original and the next version is queued. The previous version keeps answering until the new one is fully indexed, and the previous original stays in storage |
| `metadata updated` | Same bytes, but the title, publisher, year or source line changed. Updated in place, without re-indexing |
| `requeued` | Same bytes, status `FAILED` or `KEYWORD_ONLY`, and `-retry-failed` given |
| `skipped` | Already imported with this sha256, or `text_extractable` is `false` |
| `failed` | Invalid entry, missing file, checksum mismatch, wrong file type, or a storage or database error. The reason is printed |
| `would …`, `valid` | Dry-run results; `valid` means the database could not be checked |

Re-running is safe. The object key and the lookup are both keyed on the id and sha256, and
concurrent runs are serialised per id, so an unchanged entry is never imported twice. The exit
status is `0` when nothing failed, `1` when any entry failed or the run stopped, and `2` for
invalid flags.

The importer never deletes anything. Removing an entry from the manifest leaves its global
document in place. Withdrawing a global document is a separate platform-administration task, and
its entry must also leave the manifest: the importer only looks at live documents, so the next run
would import a withdrawn entry again as a new document.

## Adding a document

1. Confirm that the publisher and the file meet the legitimacy policy above. Open the publisher's
   page that links the file, and use that page as `landing_url`.
2. Download the file from the publisher and save it as `library/<publisher>/<id>.<ext>`.
3. Record its checksum and size: `shasum -a 256 <file>` and `wc -c < <file>`.
4. For a PDF, check that it has a text layer: `pdftotext <file> - | head`. If there is no text,
   set `text_extractable` to `false`, or find a searchable edition.
5. Add the entry to `manifest.json`, fill in `verification` and `license_note`, and run
   `go run ./cmd/knowledge-import -dry-run -only <id>`.
6. Import it with `-actor-email`, then start the worker if it is not already running.

## The originals are not in git

`library/` is listed in the repository's `.gitignore`. It holds third-party binary originals kept
for internal reference, and anyone can rebuild it from `source_url` with `-fetch`, verified
against the recorded checksums. If a publisher has moved or changed a file, the fetch fails for
that entry instead of importing something different. Find the publication's new official
location, review it, and update the entry.
