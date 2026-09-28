# Getting started locally

This guide runs the whole stack with Docker, fills it with a complete sample academy, and loads
the coaching knowledge the assistant uses. You do not need Go or Node.js installed: the seed and
the library import run as containers too.

## 1. Before you start

- Docker Desktop (or Docker Engine with Compose v2).
- These host ports free: 3000 (web), 55432 (PostgreSQL), 9000 and 9001 (object storage) and 8000
  (Chroma). If 8000 is taken, set `CHROMA_HOST_PORT` in `.env` to a free port and use the same port
  in `CHROMA_URL`; containers always reach Chroma on its internal address, so nothing else changes.
- A Gemini API key from https://aistudio.google.com/apikey. The workspace runs without one, but the
  assistant, AI drafts, match reviews, insights and document indexing need it.

## 2. Configure

```bash
cp .env.example .env              # PowerShell: Copy-Item .env.example .env
```

Edit `.env`:

| Variable | Set it to | Needed for |
| --- | --- | --- |
| `GEMINI_API_KEY` | your key | AI coach, AI curriculum and session drafts, match reviews, insights, indexing documents |
| `DEV_AUTH` | `true` (already set) | the local sign-in used below |
| `TOKEN_ENCRYPTION_KEY` | `openssl rand -base64 32` | Google Calendar export only |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | an OAuth client | Google sign-in and Calendar only |
| `CHROMA_HOST_PORT`, `CHROMA_URL` | a free port, e.g. `8001` and `http://localhost:8001` | only when port 8000 is taken |

Set the Gemini key before seeding if you can: the sample documents are then indexed straight away.

## 3. Start the stack

```bash
docker compose up -d --build
docker compose ps -a              # api healthy, worker and web running, migrate exited (0)
```

The first build takes a few minutes. Open http://localhost:3000.

## 4. Load the sample academy

```bash
docker compose run --rm seed -email demo@garuda-academy.test -name "Demo Coach"
```

Use your own email instead if you prefer; that account becomes the owner. The command prints what it
created and the accounts you can sign in with. Running it again for the same email changes nothing;
`docker compose down -v` empties every volume if you want to start over.

Everything is dated around the day you run it, so the calendar, curricula and analytics look
current. Every record is labelled as sample data, and the AI-looking records (two reviews, two chat
answers, the AI draft curricula) say they were written by the seed script, not by Gemini.

### Sign in

On http://localhost:3000 enter an email and a display name, then **Continue as local development
user**. Each account shows the app through a different role:

| Email | Role | Sees |
| --- | --- | --- |
| `demo@garuda-academy.test` | Owner | everything |
| `hendra.gunawan@garuda-academy.test` | Technical director | all teams |
| `maya.kusuma@garuda-academy.test` | Academy admin | all teams, members |
| `rizky.pratama@garuda-academy.test` | Head coach | U14, U16 |
| `dewi.lestari@garuda-academy.test` | Head coach | U8, U10, U12 |
| `budi.santoso@garuda-academy.test` | Assistant coach (cannot approve) | U12, U14 |
| `andi.wijaya@garuda-academy.test` | Analyst (matches only) | U14, U16 |
| `sari.wulandari@garuda-academy.test` | Strength coach | U14, U16 |
| `joko.susilo@garuda-academy.test` | Team manager (calendar, equipment) | U10, U12 |
| `fajar.nugroho@garuda-academy.test` | Player | the U14 schedule only |
| `ratna.sari@garuda-academy.test` | Parent | the U10 schedule only |

### What is in it

Garuda Football Academy in Bandung (Asia/Jakarta) with five teams. Switch team with **Active team**
at the top.

| Team | Format | Shows |
| --- | --- | --- |
| U16 | 11v11, 4 sessions a week, Sunday matches | the fullest data: xG, pressing numbers, player sheets, recovery Mondays, video sessions |
| U14 | 11v11, 3 a week, Saturday matches | the richest story: turnovers in central midfield, a fresh and a stale AI review, a sample chat |
| U12 | 9v9, 2 a week | Indonesian session titles, a postponed fixture, partial statistics |
| U10 | 7v7, 2 a week | results with shots only, no HIGH-load sessions |
| U8 | 5v5 festivals | the empty states: no curriculum, results only, no assessments |

A short tour, signed in as the owner with **U14 Garuda** active:

1. **Dashboard**: upcoming events, drafts awaiting approval, training focus, notifications.
2. **Training**: 15 weeks of sessions in every state. Open a completed one for its plan and feedback;
   open the AI draft and press **Approve session**, then **Add to calendar**.
3. **Calendar**: training, matches, video sessions, fitness testing, meetings, a cancelled friendly.
   Tick **Show cancelled**; try adding an overlapping event to see the conflict rule.
4. **Curriculum**: a completed phase, the active phase covering today, an AI draft for the next phase
   and an archived plan. On the active one choose **Schedule curriculum**: approved sessions are
   listed on the left and the curriculum's weeks on the right. Drag a session onto a day, or press
   **Auto-place on training days**, then **Add to the calendar**. On a plan with drafted sessions,
   **Approve all sessions** approves them together and opens the same planner; **Draft all sessions**
   asks the assistant for every empty outline (it uses Gemini, one request or two per session).
5. **Matches**: open the latest result (Results tab) for team statistics, the player sheet, 30-40
   zone-tagged events, the pitch map, coach observations and the sample review. The result before
   it has a review marked "Match data changed since".
6. **Analytics**: record and trends, weekly session-RPE load, training balance by theme, attendance,
   development focus; open a player for match-by-match numbers, attendance and assessments.
7. **AI Coach**: the sample conversation links to the drafted session. New questions need the key.
8. **Knowledge**: the eleven academy documents (see below) and, after the import, the global library.
9. **Settings**: members and roles, facilities, equipment. Two of the six mini goals are broken, so
   approving the U8 draft "Small-sided games festival" and adding it to the calendar warns that it
   needs six and only four are usable.

## 5. Load all the knowledge

The assistant, the curriculum generator and match reviews search two libraries: the academy's own
documents and the shared global library. Indexing runs in the `worker` container in two steps: it
extracts the text and stores it as chunks in PostgreSQL, which makes a document searchable by keyword
straight away (status KEYWORD_ONLY), then embeds the chunks with Gemini and stores the vectors in
Chroma for semantic search (status PROCESSED). The second step needs `GEMINI_API_KEY`.

If you added the key after starting the stack, apply it first:

```bash
docker compose up -d              # recreates api and worker with the new .env
```

### Academy documents (from the seed)

The seed uploads eleven fictional academy documents: the playing philosophy, the session design and
load guide, handbooks for U8-U10, U12 and U14-U16, goalkeeping, warm-up and welfare, match analysis,
receiving under pressure, an Indonesian guide on transitions and pressing, and a scanned sheet with
no text layer (it ends as OCR_REQUIRED, which is how scans are reported). Without a key they stay
KEYWORD_ONLY: searchable and citable, without semantic search. Once the key is set, queue them again
to add the vectors:

```bash
docker compose run --rm seed -email demo@garuda-academy.test -retry-documents
```

### Global coaching library

`knowledge/manifest.json` lists 21 official publications (about 1,500 pages, 172 MB) with each
file's source, checksum, age groups and topics, covering every age group:

- **Laws of the Game 2026/27** from IFAB, in English and in PSSI's official Indonesian translation.
- **PSSI**: the national curriculum *Kurikulum Pembinaan Sepakbola Indonesia* (Filanesia) and the
  youth competition game-format guide.
- **FIFA**: Handbook for Technical Directors, the Guardians child-safeguarding toolkit, the grassroots
  concussion protocol, the 11+ injury-prevention poster and the goalkeeper warm-up programme.
- **UEFA** child and youth protection toolkit; **The FA** youth and adult heading guidance;
  **US Soccer** session design; **Canada Soccer** grassroots standards and programme guide;
  **Football Australia** National Football Curriculum.
- **Australian Institute of Sport** concussion and brain health position statement (2024), and
  open-access consensus statements on training in the heat, load and illness, football nutrition,
  and the 11+ Kids trial.

The originals live in `knowledge/library/`, which git ignores because they are third-party works kept
for internal reference. Check `license_note` and `notes` in the manifest before relying on an entry:
the PSSI curriculum's imprint says *Untuk Kalangan Sendiri* (limited circulation) although PSSI invites
everyone to download and share it, so decide whether it fits your policy. Leave an entry out with
`-only`, or delete it from the manifest. Import them with the owner's email:

```bash
# Check every entry, file and checksum; nothing is written.
docker compose run --rm knowledge-import -actor-email demo@garuda-academy.test -dry-run

# Upload the originals and queue indexing. Add -fetch on a machine without knowledge/library/:
# it downloads each file from its source and keeps it only if the checksum matches.
docker compose run --rm knowledge-import -actor-email demo@garuda-academy.test

# After adding a key, queue the FAILED and KEYWORD_ONLY ones again.
docker compose run --rm knowledge-import -actor-email demo@garuda-academy.test -retry-failed
```

Re-running is safe: unchanged documents are skipped. On Linux, give `-fetch` write access to the
bind-mounted folder with `--user "$(id -u):$(id -g)"` after `run --rm`.

### Check that it worked

- **Knowledge** page: every document moves from QUEUED through PROCESSING to KEYWORD_ONLY within
  seconds, then to PROCESSED once its vectors are added, with a chunk count. Global documents show
  the scope Global. `docker compose logs -f worker` shows progress.
- **Test retrieval** on the same page: search `pressing triggers` or `menerima bola`. The result line
  says "vector plus keyword" when embeddings and Chroma are working, "keyword only" otherwise.
- **AI Coach**: ask "What does our knowledge base say about receiving under pressure?" The answer
  cites numbered sources you can open.

### Quotas

Only the vectors cost quota: keyword search works as soon as a document is KEYWORD_ONLY. Embedding
sends every chunk in batches of 32, and on the free tier each chunk counts as one request against a
daily limit of about 1,000 (`embed_content_free_tier_requests, limit: 1000` in the error), resetting at
midnight Pacific time. Each search also embeds its query. The academy documents have about 150
chunks and the global library about 2,900, so on a free key the vectors take about three days.
The worker handles this on its own: it embeds one document at a time, academy documents first,
retries a refused batch for up to about four minutes, and when the daily limit is used up it sleeps
until the reset and continues. A document that fails for another reason shows FAILED with the
upstream error. Every embedded chunk counts, even when a document fails later (for example while
Chroma is unreachable), so fix such errors first. Enabling billing on the AI Studio project raises the
limits and makes indexing far faster. Chat uses 3-5 model requests per message, so the free tier also
limits how much you can ask per day.

## 6. Everyday commands

```bash
docker compose stop               # stop, keeping all data
docker compose up -d              # start again (also applies .env changes)
docker compose logs -f api worker # follow the logs
docker compose down -v            # delete everything, including the database and documents
```

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `Bind for 0.0.0.0:8000 failed: port is already allocated` | another program uses 8000: set `CHROMA_HOST_PORT` and `CHROMA_URL` (step 2) |
| Documents FAILED with `vector indexing failed ... chroma:8000 ... no such host`, although Chroma shows healthy | the same port clash left Chroma without a network, often after copying `.env.example` over `.env` again: set `CHROMA_HOST_PORT`, run `docker compose up -d`, then the retry commands |
| The seed says the account already owns the sample academy | expected on a second run; use `-force` for another copy or `docker compose down -v` to start over |
| Documents stay KEYWORD_ONLY: "Vectors need Gemini embeddings and Chroma" | they are searchable already; for semantic search set `GEMINI_API_KEY`, `docker compose up -d`, then the retry commands above |
| Documents KEYWORD_ONLY: "Vectors are added after Gemini's daily embedding limit resets" | nothing to do: the worker continues after the reset (see Quotas) |
| The AI coach says Gemini is not configured | same as above; everything else keeps working without it |
| The sign-in page offers only Google | `DEV_AUTH=true` and `APP_ENV=development` in `.env`, then `docker compose up -d` |
