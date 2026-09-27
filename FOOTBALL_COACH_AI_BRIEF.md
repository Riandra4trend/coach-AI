<!-- Revised from the supplied Football Coach AI brief on 2026-09-22.
Selected stack: Next.js + Go + PostgreSQL + ChromaDB + Google Gemini.
This is an implementation specification, not a statement of completed functionality. -->

You are a senior full-stack engineer, AI engineer, product architect, UX designer, and database architect.

Build a production-ready web application called:

# Football Coach AI

Football Coach AI is an intelligent coaching platform for football academies, football schools, clubs, and individual coaches.

The application should combine:

* AI chatbot
* Gemini API
* Retrieval-Augmented Generation (RAG)
* football coaching knowledge base
* vector database
* team data
* player data
* match data
* training history
* curriculum builder
* training session generator
* internal calendar
* Google Calendar integration
* optional Google Classroom integration
* analytics dashboard

The most important concept is:

> This must NOT be just a chatbot that generates football drills.

It should behave like an intelligent coaching operating system that understands the coach's team, historical training, players, matches, curriculum, schedule, and football coaching knowledge.

The core loop should be:

TEAM DATA
→ MATCH DATA
→ AI ANALYSIS
→ TRAINING RECOMMENDATION
→ COACH APPROVAL
→ TRAINING CALENDAR
→ TRAINING COMPLETED
→ FEEDBACK
→ UPDATED TEAM DATA
→ NEXT RECOMMENDATION

---

# 1. TECHNOLOGY STACK

Use the following stack for Football Coach AI:

Frontend:

* Next.js App Router
* React
* TypeScript strict mode
* Tailwind CSS
* shadcn/ui
* TanStack Query for interactive API state
* React Hook Form + Zod for forms and client validation

Backend:

* Go (Golang)
* net/http + chi
* REST API defined in OpenAPI
* Streaming HTTP responses for AI chat
* Separate Go API and background worker processes sharing domain packages

Go owns domain logic, authentication, authorization, AI orchestration, RAG, integrations, and all database access. Next.js renders the UI and consumes the Go API. Next.js server actions or route handlers may act as thin API clients when needed.

Relational database:

* PostgreSQL
* Authoritative storage for organizations, teams, players, matches, training, curricula, calendar, documents, chunk text, citations, conversations, approvals, and audit records
* PostgreSQL full-text search for the keyword component of hybrid retrieval
* Application permission checks plus PostgreSQL Row Level Security

Database access and migrations:

* sqlc for typed Go queries generated from SQL
* pgx for PostgreSQL connectivity and transactions
* Goose for versioned SQL migrations
* Go owns the relational schema and migrations

Vector database:

* ChromaDB in server mode
* Explicit Gemini-generated embeddings
* Private service accessible only to authorized backend services
* Backend-controlled organization collections and a separate global knowledge collection
* PostgreSQL remains authoritative for document visibility, active versions, chunk text, and citation metadata
* Recheck retrieved chunk IDs against PostgreSQL authorization before exposing text to Gemini or the user
* Use a Go HTTP adapter or reviewed compatible client and contract-test it against the pinned Chroma server version

Authentication:

* Google OpenID Connect implemented in Go using maintained OAuth/OIDC libraries
* Server-managed opaque sessions stored as token hashes in PostgreSQL
* Secure HttpOnly cookies, CSRF protection, OAuth state and nonce verification, and session revocation
* Organization memberships, configurable permissions, team assignments, player links, and parent-player links checked in Go

AI:

* Google Gemini API through the Google GenAI Go SDK
* Configurable model IDs suitable for conversational reasoning, structured generation, and function calling
* Server-side JSON Schema and Go domain validation for every structured result
* Typed and authorized tools for all mutations

Embeddings:

* A configurable Gemini embedding model
* Consistent model, dimensions, and preprocessing for document/query vectors
* Store embedding configuration and index version metadata
* Rebuild into a new index version when the embedding configuration changes

Background jobs:

* River with PostgreSQL
* Durable Go workers for extraction, embeddings, indexing, synchronization, and notifications
* Transactional enqueue/outbox, idempotent retries, and reconciliation between PostgreSQL and ChromaDB
* Redis may be added later when caching or distributed rate limiting justifies it

Document extraction and storage:

* S3-compatible object storage for originals and exports
* Go workers using Poppler pdftotext for PDFs, DOCX XML parsing, and text/HTML parsers
* Preserve page, section, source, and paragraph metadata
* Detect scanned PDFs requiring OCR and show actionable processing status

Calendar:

* Internal calendar stored in PostgreSQL
* Google Calendar API called by Go services
* Separate authorization grant for Calendar access
* First vertical slice: platform-to-Google synchronization
* Later phase: inbound and two-way sync with explicit conflict resolution

Optional learning integration:

* Google Classroom API through Go services after coach approval

Observability:

* Structured logging with Go slog
* OpenTelemetry tracing and error tracking
* AI usage and request metadata
* Tool-call audit logging with sensitive-field redaction
* No hidden model reasoning traces in product records

Development and deployment:

* Docker Compose for the web, API, worker, PostgreSQL, and Chroma services
* Persistent storage for PostgreSQL and Chroma
* Managed PostgreSQL and object storage recommended for production
* Pin supported stable dependencies and container versions during implementation

Testing:

* Go unit and service tests
* Integration tests against real PostgreSQL and ChromaDB
* Playwright for the first complete coaching workflow
* Live smoke tests for Gemini, Google login, and Calendar with configured credentials

See TECH_STACK.md for architecture, repository structure, data ownership, API outline, and implementation order.

---

# 2. MULTI-TENANT ARCHITECTURE

The application must support:

Organization
→ Academy / Club
→ Teams
→ Players
→ Coaches

Example:

Garuda Football Academy

Teams:

U8
U10
U12
U14
U16
Senior

Each organization's data must be completely isolated from other organizations.

Every database query involving organization-specific information must respect:

organization_id

Use row-level authorization in application logic or PostgreSQL Row Level Security where appropriate.

---

# 3. USER ROLES

Support:

OWNER
ACADEMY_ADMIN
TECHNICAL_DIRECTOR
HEAD_COACH
ASSISTANT_COACH
ANALYST
STRENGTH_COACH
TEAM_MANAGER
PLAYER
PARENT

Permissions must be configurable.

Example:

OWNER:
full organization access.

TECHNICAL_DIRECTOR:
view all teams
manage curriculum
view players
view analytics

HEAD_COACH:
manage assigned teams
create training
approve AI training plans
manage team calendar

ASSISTANT_COACH:
view team
create draft sessions
add observations

PLAYER:
view own schedule
view assigned material

PARENT:
view relevant player schedule only.

---

# 4. CORE APPLICATION MODULES

Build these modules:

1. Dashboard
2. AI Coach Chat
3. Teams
4. Players
5. Training Sessions
6. Curriculum
7. Calendar
8. Matches
9. Analytics
10. Knowledge Base
11. Integrations
12. Settings

---

# 5. DASHBOARD

Create a modern coaching dashboard.

Show:

Upcoming Training
Upcoming Match
Latest Match Result
Training Focus This Week
Current Curriculum Block
Team Strengths
Team Weaknesses
Attendance
Player Alerts
Training Load
AI Recommendations

Example AI Insight cards:

"Your U14 team has lost possession in the central third more frequently across the last 3 matches."

"Finishing has only been trained once during the previous 3 weeks."

"Tomorrow's planned session has HIGH load, but there is a match the following day."

Every insight should link to supporting data.

---

# 6. AI COACH CHAT

Create a ChatGPT-style interface.

The chatbot must understand organization context.

The coach should be able to ask:

"Besok latihan apa?"

"Tim U12 saya passing-nya jelek."

"Buat latihan build-up 90 menit."

"Buat latihan berdasarkan pertandingan kemarin."

"Kenapa tim kita susah cetak gol?"

"Siapa pemain yang passing-nya paling berkembang bulan ini?"

"Apa kelemahan kita dari 5 pertandingan terakhir?"

"Buat program finishing 4 minggu."

"Tambahkan latihan ini ke hari Kamis."

"Jadwalkan setiap Selasa dan Kamis selama satu bulan."

"Pindahkan latihan besok ke Jumat."

"Buat latihan untuk 14 pemain saja."

"Besok lapangan hanya setengah."

"Berapa cones yang dibutuhkan?"

"Apakah kita terlalu banyak latihan build-up bulan ini?"

The AI must retrieve data before answering whenever relevant.

---

# 7. AI ORCHESTRATION

Do NOT send every user message directly to Gemini without context.

Implement an AI orchestration layer.

Flow:

User Message

↓

Intent Classification

↓

Context Retrieval

↓

RAG Retrieval

↓

Relevant Database Queries

↓

Prompt Construction

↓

Gemini

↓

Structured Response

↓

Optional Tool Action

---

# 8. INTENT CLASSIFICATION

Classify user messages into one or more intents.

Examples:

GENERAL_COACHING_QUESTION

TRAINING_SESSION_REQUEST

CURRICULUM_REQUEST

TEAM_ANALYSIS

PLAYER_ANALYSIS

MATCH_ANALYSIS

TRAINING_ANALYSIS

CALENDAR_QUERY

CALENDAR_CREATE

CALENDAR_UPDATE

CALENDAR_DELETE

MATCH_PREPARATION

RECOVERY_SESSION

EQUIPMENT_QUERY

KNOWLEDGE_QUERY

PLAYER_DEVELOPMENT_PLAN

GOOGLE_CALENDAR_ACTION

GOOGLE_CLASSROOM_ACTION

The model should support multiple intents simultaneously.

---

# 9. AI CONTEXT BUILDER

Before calling Gemini, construct context.

Possible contextual sources:

Active organization

Active team

Team profile

Player availability

Current curriculum

Recent training history

Upcoming training

Upcoming matches

Previous matches

Player performance

Coach notes

Equipment inventory

Facilities

Team playing philosophy

Knowledge-base RAG documents

Only retrieve relevant context.

Do NOT put the entire database into every prompt.

---

# 10. RAG KNOWLEDGE BASE

Create a knowledge base containing trusted football coaching documents.

Examples:

PSSI / Filanesia
FIFA Training Centre
FIFA Football for Schools
UEFA coaching resources
Football Australia National Curriculum
England FA youth development
Long-term player development research
Sports science papers
Small-sided game research
Youth strength and conditioning
Injury-prevention guidelines
Talent-development research

Documents may include:

PDF
DOCX
TXT
Markdown
Web page text

---

# 11. DOCUMENT INGESTION PIPELINE

Build an administrator interface:

Knowledge Base
→ Upload Document

Pipeline:

Upload document

↓

Extract text

↓

Clean text

↓

Detect sections/headings

↓

Chunk document

↓

Generate embeddings in the Go worker using the configured Gemini embedding model

↓

Store authoritative chunk text and citations in PostgreSQL; store embeddings and retrieval metadata in ChromaDB

Each PostgreSQL chunk record and its linked ChromaDB index record should collectively contain the following fields. Embedding vectors live in ChromaDB; authoritative chunk text, visibility, document version, and citation metadata live in PostgreSQL:

id
organization_id if private document
document_id
title
source
source_type
author
publication_year
page_number
section_title
chunk_index
chunk_text
embedding
metadata
created_at

Support:

GLOBAL KNOWLEDGE

and

ORGANIZATION KNOWLEDGE

Global knowledge:
official curriculum and sports-science resources.

Organization knowledge:
club philosophy
academy curriculum
internal coaching manual.

---

# 12. SMART CHUNKING

Do not blindly split every document every N characters.

Prefer semantic chunking.

Preserve:

Heading
Subheading
Paragraph
Page number
Source citation

Target chunk size roughly:

500–1,200 tokens

with controlled overlap.

Each chunk must preserve its citation metadata.

---

# 13. RAG RETRIEVAL

For a coaching query:

1. rewrite the query for retrieval if necessary,
2. generate embedding,
3. resolve permitted organization/global ChromaDB collections in the Go backend,
4. search using explicit query embeddings and apply metadata filters within the query,
5. reauthorize candidate chunk IDs and active document versions in PostgreSQL before exposing their text to external services,
6. combine authorized candidates with PostgreSQL full-text results and optionally rerank,
7. recheck visibility, enforce the context budget, and send the best authorized chunks into Gemini.

Use hybrid retrieval:

semantic similarity

*

PostgreSQL full-text search

where appropriate.

Avoid returning irrelevant chunks simply because embedding similarity is high.

---

# 14. RAG CITATIONS

Every recommendation derived from the knowledge base should optionally expose citations.

Example:

Sources:

FIFA Football for Schools
Football Australia National Curriculum
IOC Youth Athletic Development Consensus

The UI should allow the coach to click:

"View Sources"

Then show:

document
section
page
relevant excerpt

Never fabricate references.

---

# 15. SYSTEM PROMPT FOR GEMINI

Gemini should receive a system instruction similar to:

"You are an evidence-informed football coaching assistant.

You help football coaches create age-appropriate, practical, and contextual training.

Prioritize the team's actual data whenever available.

When relevant, use retrieved coaching knowledge.

Never fabricate team statistics.

Distinguish between:

known team data,
coach observation,
AI interpretation,
and general coaching recommendation.

Consider:

age group,
training history,
recent matches,
upcoming matches,
player availability,
facility,
equipment,
training load,
and curriculum.

Do not behave like a static drill generator.

Connect training recommendations to observed football problems."

---

# 16. TEAM DATABASE MODEL

Create:

Team

Fields:

id
organization_id
name
age_group
level
season

preferred_formation
alternative_formations

playing_philosophy

attacking_principles
defensive_principles
transition_principles

training_days
typical_session_duration

match_day

current_curriculum_id

created_at
updated_at

---

# 17. PLAYER MODEL

Player:

id
organization_id
team_id

first_name
last_name

date_of_birth

position
secondary_positions

dominant_foot

shirt_number

height
weight

status

technical_rating
tactical_rating
physical_rating
psychological_rating
social_rating

strengths
weaknesses

development_goals

created_at
updated_at

Do not rely only on static ratings.

Also maintain historical assessments.

---

# 18. PLAYER ASSESSMENTS

PlayerAssessment:

player_id
date
assessor_id

technical

passing
receiving
dribbling
shooting
finishing

tactical

scanning
positioning
decision_making
support
pressing

physical

speed
acceleration
strength
agility
endurance

psychological

confidence
focus
resilience

social

communication
teamwork
leadership

notes

This allows trend analysis.

---

# 19. MATCH MODEL

Match:

id
organization_id
team_id

opponent
competition
match_type

date
location

score_for
score_against

formation

possession
shots
shots_on_target
xg

passes
passes_completed

progressive_passes

final_third_entries

turnovers

recoveries

duels_won

pressing_metrics

notes

video_url

---

# 20. PLAYER MATCH STATISTICS

PlayerMatchStat:

match_id
player_id

started

minutes

goals
assists

passes
passes_completed

progressive_passes

shots
shots_on_target

dribbles
successful_dribbles

duels
duels_won

recoveries

interceptions

tackles

turnovers

custom_metrics JSONB

---

# 21. COACH OBSERVATIONS

Quantitative data will often be incomplete.

Support qualitative observations.

CoachObservation:

team_id
player_id optional
match_id optional
training_id optional

category

observation

severity

tags

created_by
created_at

Example:

"Midfielders rarely scan before receiving."

Tag:

receiving
scanning
build_up

AI must be able to retrieve these observations.

---

# 22. TRAINING SESSION MODEL

TrainingSession:

id
organization_id
team_id

title

date
start_time
end_time

duration

primary_objective

secondary_objectives

age_group

training_load

player_count

status

AI_GENERATED
or
COACH_CREATED

equipment

coach_notes

ai_reasoning_summary

created_by

---

# 23. TRAINING ACTIVITY MODEL

TrainingActivity:

training_session_id

sequence

title

activity_type

duration

player_count

area_width
area_length

objective

setup

rules

coaching_points

progression

regression

success_metrics

equipment

diagram_data optional

---

# 24. TRAINING GENERATOR

Gemini must produce structured JSON.

Example:

{
"title": "Playing Through Pressure",
"primary_objective": "Improve build-up against high press",
"duration_minutes": 90,
"training_load": "MEDIUM",
"why_this_session": "...",
"activities": [
{
"title": "Scanning Activation",
"duration_minutes": 10,
"objective": "...",
"setup": "...",
"rules": [],
"coaching_points": [],
"progressions": [],
"regressions": [],
"equipment": []
}
],
"equipment": [],
"success_metrics": []
}

Validate output in Go using JSON Schema and domain rules. Use Zod for frontend forms and UI-boundary validation. Check that activity durations sum to the session duration and that cited records were actually retrieved.

Never trust raw LLM output.

---

# 25. AI TRAINING PROPOSAL UI

When AI generates training:

Display a visual card.

Example:

Playing Through Pressure

U12

90 minutes

Medium Load

Primary objective:
Build-up under pressure

Activities:

1. Movement + ball activation — 10 min
2. Receiving under pressure — 15 min
3. 4v4+3 positional game — 20 min
4. 7v7 build-up game — 25 min
5. Match game — 15 min
6. Reflection — 5 min

Equipment:

20 cones
12 balls
16 bibs
2 goals

Buttons:

Edit

Regenerate

Make Easier

Make Harder

Shorten to 60 min

Adjust Player Count

Save to Training Library

Add to Calendar

---

# 26. CHAT → ACTION SYSTEM

Gemini should use function/tool calling.

Available tools:

get_active_team

get_team_profile

get_recent_matches

get_match_details

get_player_profile

get_player_performance_history

get_training_history

get_upcoming_schedule

get_curriculum

get_equipment_inventory

search_knowledge_base

create_training_draft

update_training_draft

save_training

create_calendar_event

update_calendar_event

delete_calendar_event

sync_google_calendar

create_google_classroom_material

The model should never directly modify the database.

All mutations must go through tools.

---

# 27. APPROVAL WORKFLOW

AI actions should have safety levels.

READ:
execute immediately.

DRAFT:
execute immediately.

WRITE:
require confirmation.

Examples:

Read player stats:
no confirmation.

Generate training:
no confirmation.

Save training:
confirmation optional depending on user action.

Add calendar event:
require explicit user intent.

Delete event:
require explicit confirmation.

Do not interpret:

"That looks good"

as permission to delete or reschedule something unrelated.

---

# 28. TRAINING LIBRARY

Create reusable training library.

Filters:

Age Group
Objective
Technical
Tactical
Physical
Duration
Player Count
Equipment
Difficulty
Author
AI Generated
Coach Created

Coach can save AI-generated sessions.

Allow:

Duplicate
Edit
Schedule
Share
Archive

---

# 29. CURRICULUM BUILDER

Allow coach to generate:

4-week
6-week
8-week
12-week
half-season
full-season

curriculum.

Example request:

"Create a 6-week U12 curriculum focused on passing and build-up."

Gemini should create:

Week 1
Receiving fundamentals

Week 2
Passing support

Week 3
Playing through pressure

Week 4
Progressing through lines

Week 5
Build-up principles

Week 6
Application + assessment

Each week may contain one or more sessions.

---

# 30. CURRICULUM DATA MODEL

Curriculum:

id
team_id

title
description

start_date
end_date

status

development_objectives

CurriculumBlock:

curriculum_id

sequence

title

start_date
end_date

technical_focus
tactical_focus
physical_focus
psychological_focus
social_focus

CurriculumSessionTemplate:

block_id
session_template_id

---

# 31. CURRICULUM → CALENDAR

Coach should be able to click:

"Schedule Curriculum"

The application should automatically map sessions to available team training days.

Check for:

matches
tournaments
holidays
existing training
facility conflicts

Show preview first.

Example:

Tuesday 6 Oct
Receiving under pressure

Thursday 8 Oct
Passing combinations

Sunday 11 Oct
Match

Allow coach to adjust before confirming.

---

# 32. INTERNAL CALENDAR

Create monthly / weekly / agenda views.

Event types:

TRAINING
MATCH
FRIENDLY
TOURNAMENT
RECOVERY
VIDEO_SESSION
ASSESSMENT
TEAM_MEETING
INDIVIDUAL_SESSION

Calendar should support:

drag and drop
resize
recurring events
filters
team color tags
coach filters
player filters

---

# 33. GOOGLE CALENDAR INTEGRATION

Use Google OAuth.

Allow users to select:

Google Calendar to connect

Synchronization mode:

Platform → Google

Google → Platform

Two-way

Store:

google_calendar_id
google_event_id
sync_status
last_synced_at

Prevent duplicate events.

---

# 34. GOOGLE CALENDAR EVENT

Example:

Title:

[U14] Build-up Under Pressure

Description:

Objective:
Improve playing through first-line press.

Duration:
90 min

Players:
18

Activities:

1. Activation
2. Receiving orientation
3. 4v4+3 possession
4. 7v7 build-up
5. Match game

Equipment:
20 cones
12 balls
18 bibs

Link:

Open Full Training Plan

---

# 35. GOOGLE CLASSROOM

Make this optional.

Use it for:

learning materials
player homework
match analysis
video review
tactical education

Example:

AI generates:

Playing Through High Press

Material:

key principles
tactical diagram
video link
reflection questions

Coach approves.

Then publish to Google Classroom.

---

# 36. EQUIPMENT INVENTORY

Equipment:

organization_id

name

quantity

condition

location

Examples:

football
cone
flat marker
bib
mini goal
full goal
pole
ladder
hurdle

Before scheduling training:

AI should compare required equipment with inventory.

If missing:

show warning.

Example:

Required:
20 cones

Available:
14

AI recommendation:

"Use flat markers for the remaining six."

---

# 37. MATCH ANALYSIS

Coach should be able to record/import match statistics.

AI should identify patterns.

Example:

Coach asks:

"Kenapa kita sering kehilangan bola?"

AI retrieves:

last 5 matches

turnovers

field zones

player observations

training history

Then answer:

"The strongest repeated pattern is possession loss after central midfield receives under back pressure."

Then recommend training.

---

# 38. TRAINING FEEDBACK

After training:

send coach prompt:

"How did the session go?"

Quick options:

Very Good
Good
Average
Poor

Capture:

actual attendance

actual duration

session difficulty

RPE

objective achieved?

what worked?

what failed?

player notes

injuries

Use feedback as future AI context.

---

# 39. PLAYER DEVELOPMENT

Create Player Profile page.

Sections:

Overview
Position
Development Goals
Match Stats
Training Stats
Attendance
Assessments
Coach Notes
AI Insights

Example AI:

"Dimas' pass completion has improved across the last four assessments, but performance under pressure remains inconsistent."

Avoid permanent labels.

Prefer:

"Current development area"

instead of:

"Bad passer."

---

# 40. TEAM ANALYTICS

Charts:

Win / Draw / Loss

Goals For

Goals Against

Possession

Passing Completion

Shots

Turnovers

Final Third Entries

Training Attendance

Training Objectives Distribution

Training Load

Development Focus Distribution

Example:

Technical
Tactical
Physical
Psychological
Social

Allow date filters.

---

# 41. TRAINING BALANCE ANALYTICS

Track what the team trains.

Example:

Previous 30 days:

Build-up: 32%
Finishing: 8%
1v1: 15%
Defending: 18%
Transition: 20%
Set Pieces: 7%

AI can surface:

"You have trained build-up in 6 of your last 8 sessions, while finishing has only appeared once."

---

# 42. KNOWLEDGE BASE PAGE

Admin UI:

Knowledge Base

Documents

Search

Collections

Upload

Status

Embedding status

Example:

FIFA Football for Schools
Processed
438 chunks

Football Australia Curriculum
Processed
827 chunks

PSSI Filanesia
Processed
295 chunks

Allow:

Re-index

Delete

View chunks

Test search

---

# 43. RAG DEBUGGER

Create internal admin/debug interface.

Input:

"passing U12 under pressure"

Display:

retrieved chunks

similarity scores

source

section

page

reranking score

final selected chunks

This is essential for debugging RAG quality.

---

# 44. CONVERSATION MEMORY

Maintain two kinds of memory.

Short-term:

current conversation.

Long-term:

structured team memory.

Do NOT rely on LLM conversation history for long-term football facts.

Persist important facts into database entities.

Example:

Coach says:

"We normally train Tuesday and Thursday."

Offer to save:

training_days = Tuesday, Thursday.

---

# 45. AI CONTEXT STORAGE

Store conversation:

Conversation

Message

ToolCall

ToolResult

ReferencedEntity

ReferencedDocuments

This enables auditability.

---

# 46. SECURITY

Implement:

tenant isolation

role-based permissions

secure OAuth token storage

encryption at rest where required

API rate limiting

input validation

file upload validation

audit log

never expose hidden system prompts

never expose one academy's data to another.

---

# 47. AI COST CONTROL

Implement:

context trimming

embedding caching

query caching

RAG top-k limits

model routing

summarized conversation memory

Do not send unnecessary database records to Gemini.

---

# 48. RESPONSIVENESS

Application must work well on:

Desktop

Tablet

Mobile

Coaches frequently use phones while standing on the field.

Training plan pages must therefore be highly mobile-friendly.

---

# 49. UI DESIGN

Style:

modern sports-performance platform

clean

professional

minimal

high information density without clutter

Think:

Linear
Notion
modern analytics dashboard
professional football performance software

Avoid childish football graphics.

Use clear cards and data visualization.

---

# 50. MAIN SIDEBAR

Create:

Dashboard

AI Coach

Calendar

Teams

Players

Training

Curriculum

Matches

Analytics

Knowledge

Integrations

Settings

---

# 51. AI COACH PAGE LAYOUT

Desktop:

Left:

conversation history

Center:

chat

Right:

Context panel

The context panel can show:

Active Team
Next Match
Recent Match
Current Curriculum
Available Players
Current Training Week

Allow user to change active team.

---

# 52. CONTEXT CHIPS

When AI uses data, show chips.

Example:

Using:

U14 Team

Last 3 Matches

Training History: 4 Weeks

Current Curriculum

FIFA Knowledge Base

Coach can inspect sources.

---

# 53. COMMAND SUGGESTIONS

Show quick actions:

Create Training

Analyze Last Match

Build Curriculum

Plan This Week

Review Player Development

Create Match Preparation

Ask Knowledge Base

---

# 54. EXAMPLE USER FLOW

Coach logs in.

Selects:

U12.

Dashboard shows:

Next Match:
Sunday vs Persib Academy

Recent issue:
high turnovers under pressure.

Coach opens AI Coach.

Types:

"Besok enaknya latihan apa?"

AI calls:

get_active_team

get_recent_matches

get_training_history

get_upcoming_schedule

search_knowledge_base

AI responds:

"Based on your last two matches, the recurring issue is receiving under pressure in midfield.

I recommend a 75-minute session focused on scanning, body orientation, and supporting angles."

Display session.

Coach:

"Tambahkan finishing 15 menit."

AI modifies draft.

Coach:

"Oke masukin Kamis jam 16:00."

AI calls:

create_calendar_event.

Then:

sync_google_calendar.

The event appears in both calendars.

After training:

Coach receives:

"How did today's session go?"

Coach:

"Bagus tapi anak-anak masih lambat scanning."

System stores observation.

Next training recommendation considers it.

---

# 55. SECOND EXAMPLE

Coach:

"Kita kalah 3-0 kemarin, buat latihan."

AI should NOT automatically create shooting exercises.

First retrieve match data.

Suppose:

Shots:

Opponent 10
Team 3

Final third entries:
low

Then explain:

"The issue appears to be chance creation rather than finishing."

Recommend:

progression into final third.

---

# 56. THIRD EXAMPLE

Coach:

"Buat latihan passing."

AI should inspect:

age group

duration

players

previous training

upcoming match.

If active team is U8:

recommend simple passing games.

If U17:

recommend more complex passing under tactical pressure.

Same request must produce developmentally appropriate results.

---

# 57. DATABASE SEARCH VS VECTOR SEARCH

Use relational database queries for:

team facts

player facts

match statistics

calendar

training history

attendance

curriculum.

Use vector search for:

football coaching knowledge

manuals

curriculum documents

research

coach notes when semantic retrieval is useful.

Do not embed everything blindly.

---

# 58. ANALYTICS QUERY TOOL

Build a safe structured analytics layer.

Gemini should not generate arbitrary SQL directly against production DB.

Create safe tools.

Example:

get_team_match_summary

get_player_trend

get_training_focus_distribution

get_attendance_summary

get_team_performance_trend

get_recent_observations

Parameters must be validated.

---

# 59. EVENT-DRIVEN AUTOMATION

When:

MATCH_COMPLETED

trigger:

generate match summary

identify development themes

suggest next training.

When:

TRAINING_COMPLETED

trigger:

request feedback.

When:

CURRICULUM_UPDATED

trigger:

check upcoming schedule.

When:

CALENDAR_CHANGED

trigger:

sync Google Calendar.

---

# 60. NOTIFICATIONS

Support:

in-app

email optional

push optional.

Examples:

Training tomorrow

Match tomorrow

Training plan waiting for approval

Missing player availability

Post-training feedback requested

Calendar sync failed

---

# 61. ERROR HANDLING

Handle:

Gemini unavailable

embedding API failure

vector search failure

Google token expired

calendar conflict

document processing failure

malformed LLM response

timeout

missing team data

Do not crash the user experience.

Show actionable error states.

---

# 62. DEVELOPMENT PHASES

Implement in phases.

## Phase 1 — Foundation

Authentication

Organizations

Teams

Players

Basic dashboard

Internal calendar

Training database

## Phase 2 — AI Coach

Gemini chat

intent classifier

tool calling

team context

training generation

## Phase 3 — RAG

document upload

chunking

Gemini embeddings

ChromaDB

hybrid retrieval

citations

## Phase 4 — Football Intelligence

match data

player assessments

training history

AI team analysis

AI player analysis

## Phase 5 — Curriculum

curriculum generator

training blocks

schedule curriculum

adaptive recommendations

## Phase 6 — Integrations

Google Calendar

Google Classroom

notifications

## Phase 7 — Analytics

team trends

player development

training distribution

AI proactive insights

---

# 63. FIRST IMPLEMENTATION TARGET

Do not try to implement everything simultaneously.

Build a working vertical slice first:

Login

↓

Create Academy

↓

Create Team

↓

Create Players

↓

Upload Football Curriculum PDF

↓

Document processing

↓

Embeddings

↓

ChromaDB

↓

Chat with Gemini

↓

RAG search

↓

Generate Training

↓

Save Training

↓

Add Training to Internal Calendar

↓

Google Calendar Sync

This vertical slice must work end-to-end before implementing advanced analytics.

---

# 64. REQUIRED DELIVERABLES

Generate:

1. architecture proposal
2. folder structure
3. database schema
4. PostgreSQL SQL migrations, sqlc query definitions, and generated Go data access
5. API design
6. Gemini integration
7. embedding pipeline
8. ChromaDB configuration and a tested Go adapter
9. Go RAG service with Chroma semantic search and PostgreSQL full-text search
10. AI tool/function architecture
11. authentication
12. multi-tenant authorization
13. initial UI
14. chatbot page
15. training generator
16. calendar
17. Go Google Calendar integration, starting with platform-to-Google sync
18. Docker configuration
19. environment variables example
20. seed data
21. setup instructions
22. tests for Go services, PostgreSQL/Chroma integration, and the Next.js end-to-end flow

---

# 65. CODE QUALITY

Use:

TypeScript strict mode.

Clear domain boundaries in the Go backend and the Next.js frontend. Go owns business logic and database access; the Next.js application consumes its API.

Do not put all AI logic into one API endpoint. Implement separate Go packages for intent classification, context building, retrieval, Gemini calls, schema validation, tool dispatch, and approval enforcement.

Suggested modules:

/ai
/rag
/teams
/players
/training
/curriculum
/matches
/calendar
/knowledge
/integrations
/auth
/analytics

Write reusable services.

---

# 66. TESTING

Create tests for:

tenant isolation

RAG retrieval

document chunking

training schema generation

tool calling

calendar conflicts

Google Calendar sync

permissions

AI structured-output validation.

---

# 67. FINAL PRODUCT PRINCIPLE

The product must evolve from:

"Ask AI for a football drill."

into:

"AI understands my academy, my team, my players, my matches, my training history, my curriculum, and my schedule, and helps me decide what to train next."

The product intelligence should come from the combination of:

Gemini reasoning

*

RAG football knowledge

*

structured team database

*

match data

*

player data

*

training history

*

coach observations

*

calendar context.

Never use RAG as the only source of intelligence.

The core architecture must distinguish:

KNOWLEDGE

from

TEAM FACTS.

Knowledge is retrieved through ChromaDB and PostgreSQL full-text search, with canonical chunk text, source metadata, and access checks in PostgreSQL.

Team facts come primarily from PostgreSQL relational data.

Gemini combines both to produce recommendations.

Start by designing the complete architecture and database schema.

Then implement Phase 1 and the first working vertical slice.

Do not use mock APIs for core functionality when the actual integration can reasonably be implemented.
