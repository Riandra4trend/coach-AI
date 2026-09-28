"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { api, dateTime, orgPath, queryString, streamMessage, useResource } from "../../lib/api";
import type { CalendarEvent, Citation, Conversation, CurriculumSuggestion, Items, Message, Training } from "../../lib/types";
import { permissionsFor, todayIn, trainingDayCount } from "../../lib/curriculum";
import { useWorkspace } from "../../components/session";
import { RequireTeam } from "../../components/shell";
import { Badge, Empty, ErrorNotice, Loading, PageHeading } from "../../components/ui";
import { AnswerMarkdown } from "../../components/chat/markdown";
import { SourceList } from "../../components/chat/sources";
import { CurriculumCard } from "../../components/chat/curriculum-card";
import { draftCurriculum, readSuggestion, runningDrafts, upcomingStart, type DraftState } from "../../components/chat/curriculum-draft";
import styles from "../../components/chat/chat.module.css";

const suggestions = [
  "Besok enaknya latihan apa?",
  "Buat latihan build-up 90 menit untuk 14 pemain",
  "Apa kelemahan kita dari pertandingan terakhir?",
  "Apakah kita terlalu banyak latihan build-up bulan ini?",
  "What does our knowledge base say about receiving under pressure?",
];

type Turn = {
  id: string; role: "user" | "assistant"; content: string; sources?: Citation[]; trainingId?: string;
  suggestion?: CurriculumSuggestion; curriculumId?: string;
  /** The start date the stored answer suggested, when `suggestion` was moved past it. */
  suggestedStart?: string;
  /** Stored by the server, so `id` is the message id. */
  saved: boolean;
  /** The answer is still streaming. */
  answering?: boolean;
};
/** The question being answered and its answer, shown after the stored history until a refetch holds them. */
type Exchange = { conversationId: string; question: Turn; answer: Turn };
type DraftTarget = { conversationId: string; messageId: string; teamId: string };

function storedTurn(message: Message, today: string): Turn {
  const metadata = message.metadata ?? {};
  const suggestion = readSuggestion(metadata.curriculum_suggestion);
  const curriculumId = metadata.curriculum_id || undefined;
  return {
    id: message.id,
    role: message.role === "user" ? "user" : "assistant",
    content: message.content,
    // Answers stored without sources may hold null here, which the Markdown renderer cannot take.
    sources: Array.isArray(metadata.sources) ? metadata.sources : undefined,
    trainingId: metadata.training_id,
    // An older answer's start date may have passed since it was written. A linked answer keeps
    // showing what it suggested; the curriculum has its own dates.
    suggestion: suggestion && !curriculumId ? upcomingStart(suggestion, today) : suggestion,
    suggestedStart: suggestion?.start_date,
    curriculumId,
    saved: true,
  };
}

export default function CoachPage() {
  const { organizationId, teamId, team, organization, capabilities } = useWorkspace();
  const cache = useQueryClient();
  // The Curriculum page's rule for "Generate with AI".
  const can = permissionsFor(organization?.role);
  const canDraft = can.write && can.ai;
  const timezone = organization?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  // The academy's date when the page opened, against which a suggested start may have passed.
  const [openedAt] = useState(() => Date.now());
  const today = todayIn(timezone, openedAt);
  const [conversationId, setConversationId] = useState("");
  // Other modules link here with ?prompt= to hand a question over. It only fills the box: the
  // coach still decides whether to send it.
  const params = useSearchParams();
  const [draft, setDraft] = useState(() => (params.get("prompt") ?? "").slice(0, 2000));
  const [exchange, setExchange] = useState<Exchange | null>(null);
  const [streaming, setStreaming] = useState(false);
  const [sendError, setSendError] = useState<unknown>(null);
  const [sources, setSources] = useState<Citation[]>([]);
  const [tools, setTools] = useState<string[]>([]);
  const [proposal, setProposal] = useState<Training | null>(null);
  // Curriculum drafts by the message id of the answer that proposed them, so they survive the
  // refetch that replaces the live answer. Drafts still running from an earlier visit show as pending.
  const [drafts, setDrafts] = useState<Record<string, DraftState>>(() =>
    Object.fromEntries([...runningDrafts().keys()].map((id): [string, DraftState] => [id, { status: "pending" }])));
  const abort = useRef<AbortController | null>(null);
  const scroller = useRef<HTMLDivElement | null>(null);

  // Another team starts from an empty conversation.
  const [shownTeam, setShownTeam] = useState(teamId);
  if (shownTeam !== teamId) {
    setShownTeam(teamId);
    setConversationId("");
    setExchange(null);
    setProposal(null);
    setSources([]);
  }

  const messagesPath = (conversation: string) => orgPath(organizationId, `/conversations/${conversation}/messages`);
  const conversations = useResource<Items<Conversation>>(
    organizationId && teamId ? orgPath(organizationId, `/conversations${queryString({ team_id: teamId })}`) : null);
  const history = useResource<Items<Message>>(organizationId && conversationId ? messagesPath(conversationId) : null);
  // The window is fixed for the visit: an inline `new Date()` would change the query key on every
  // render and refetch in a loop.
  const [scheduleWindow] = useState(() => ({
    from: new Date().toISOString(),
    to: new Date(Date.now() + 21 * 86400000).toISOString(),
  }));
  const upcoming = useResource<Items<CalendarEvent>>(
    organizationId && teamId
      ? orgPath(organizationId, `/calendar/events${queryString({ team_id: teamId, ...scheduleWindow })}`)
      : null);

  const stored = useMemo(() => (history.data?.items ?? []).map((message) => storedTurn(message, today)), [history.data, today]);
  const turns = useMemo(() => {
    if (!exchange || exchange.conversationId !== conversationId) return stored;
    // Once the refetched history holds the answer, the stored copy replaces the live one.
    if (exchange.answer.saved && stored.some((turn) => turn.id === exchange.answer.id)) return stored;
    return [...stored, exchange.question, exchange.answer];
  }, [stored, exchange, conversationId]);

  useEffect(() => { scroller.current?.scrollTo({ top: scroller.current.scrollHeight }); }, [turns, drafts]);
  useEffect(() => () => abort.current?.abort(), []);
  useEffect(() => {
    let active = true;
    for (const [id, running] of runningDrafts()) {
      void running.then((state) => { if (active) setDrafts((current) => ({ ...current, [id]: state })); });
    }
    return () => { active = false; };
  }, []);

  const activeConversation = useMemo(
    () => conversations.data?.items.find((item) => item.id === conversationId) ?? null,
    [conversations.data, conversationId]);

  function startDraft(target: DraftTarget, suggestion: CurriculumSuggestion) {
    setDrafts((current) => ({ ...current, [target.messageId]: { status: "pending" } }));
    // Joins the draft already running for this answer instead of starting a second one.
    void draftCurriculum(cache, { organizationId, ...target }, suggestion)
      .then((state) => setDrafts((current) => ({ ...current, [target.messageId]: state })));
  }

  async function send(message: string) {
    if (!message.trim() || streaming) return;
    setSendError(null);
    setProposal(null);
    setTools([]);
    setStreaming(true);
    const controller = new AbortController();
    abort.current = controller;
    const answerId = `pending-${Date.now()}`;
    const conversationTeam = activeConversation?.team_id || teamId;
    // Changes the live answer; does nothing once the exchange was cleared (new conversation or team).
    const updateAnswer = (change: (turn: Turn) => Partial<Turn>) => setExchange((current) =>
      current?.answer.id === answerId ? { ...current, answer: { ...current.answer, ...change(current.answer) } } : current);
    const outcome: { messageId?: string; trainingId?: string; suggestion?: CurriculumSuggestion } = {};
    try {
      let id = conversationId;
      if (!id) {
        const created = await api<Conversation>(orgPath(organizationId, "/conversations"), {
          method: "POST", body: { team_id: teamId, title: "New conversation" },
        });
        id = created.id;
        setConversationId(id);
        void conversations.refetch();
      }
      setExchange({
        conversationId: id,
        question: { id: `local-${Date.now()}`, role: "user", content: message, saved: false },
        answer: { id: answerId, role: "assistant", content: "", saved: false, answering: true },
      });
      setDraft("");
      await streamMessage(messagesPath(id), message, controller.signal, (event) => {
        if (event.event === "text") {
          const chunk = (event.data as { text: string }).text;
          updateAnswer((turn) => ({ content: turn.content + chunk }));
        }
        if (event.event === "context") {
          // Each event carries every source found so far, so the latest list replaces the last.
          const context = event.data as { sources?: Citation[]; tools?: string[] };
          const found = context.sources;
          if (found?.length) {
            setSources(found);
            updateAnswer(() => ({ sources: found }));
          }
          if (context.tools?.length) setTools((current) => [...new Set([...current, ...context.tools!])]);
        }
        if (event.event === "proposal") {
          const session = event.data as Training;
          setProposal(session);
          updateAnswer(() => ({ trainingId: session.id }));
        }
        if (event.event === "curriculum_suggestion") {
          const suggestion = readSuggestion(event.data);
          outcome.suggestion = suggestion;
          if (suggestion) updateAnswer(() => ({ suggestion }));
        }
        if (event.event === "done") {
          const done = event.data as { message_id?: string; training_id?: string };
          outcome.messageId = done.message_id;
          outcome.trainingId = done.training_id;
        }
      });
      // The answer is stored: from here on it goes by its message id, like the refetched copy.
      const messageId = outcome.messageId;
      updateAnswer((turn) => ({
        answering: false,
        trainingId: turn.trainingId ?? outcome.trainingId,
        ...(messageId ? { id: messageId, saved: true } : {}),
      }));
      void cache.invalidateQueries({ queryKey: [messagesPath(id)] });
      // Started here, once per answer, rather than from an effect that StrictMode runs twice.
      if (outcome.suggestion && messageId && canDraft && capabilities.gemini) {
        startDraft({ conversationId: id, messageId, teamId: conversationTeam }, outcome.suggestion);
      }
    } catch (failure) {
      if (!controller.signal.aborted) setSendError(failure);
    } finally {
      updateAnswer(() => ({ answering: false }));
      setStreaming(false);
      abort.current = null;
    }
  }

  function newConversation() {
    setConversationId("");
    setExchange(null);
    setProposal(null);
    setSources([]);
  }

  const teamDefault = trainingDayCount(team?.training_days ?? []);

  return (
    <>
      <PageHeading
        title="AI coach"
        description={team
          ? `Grounded in ${team.name}: squad, training history, schedule, equipment and your knowledge library.`
          : "Select a team to start."}
        actions={<button className="button secondary" type="button" onClick={newConversation}>New conversation</button>}
      />
      {!capabilities.gemini && (
        <p className="notice warning">
          Gemini is not configured on this server, so the assistant cannot answer. Set GEMINI_API_KEY and restart the API.
          Everything else in the workspace keeps working.
        </p>
      )}
      <RequireTeam>
        <div className="coach-layout">
          <aside className="card">
            <h2>Conversations</h2>
            {conversations.isLoading && <Loading label="Loading…" />}
            <ErrorNotice error={conversations.error} />
            <div className="stack" style={{ marginTop: 8 }}>
              {(conversations.data?.items ?? []).length === 0 && <p className="muted small">No conversations yet.</p>}
              {(conversations.data?.items ?? []).map((item) => (
                <button
                  key={item.id}
                  type="button"
                  className={`chip${item.id === conversationId ? " active" : ""}`}
                  style={{ textAlign: "left", borderColor: item.id === conversationId ? "var(--green-600)" : undefined }}
                  onClick={() => { setConversationId(item.id); setProposal(null); }}
                >
                  {item.title}
                </button>
              ))}
            </div>
          </aside>

          <section className="card chat-panel">
            <div className="messages" ref={scroller}>
              {history.isLoading && turns.length === 0 && <Loading label="Loading conversation…" />}
              <ErrorNotice error={history.error} />
              {turns.length === 0 && !history.isLoading && (
                <Empty title="Ask about this team">
                  <p>The assistant reads your team&apos;s own records before answering, and cites knowledge documents when it uses them.</p>
                </Empty>
              )}
              {turns.map((turn) => (
                <article className={`message ${turn.role}`} key={turn.id}>
                  <div className="role">{turn.role === "user" ? "You" : "AI coach"}</div>
                  {turn.role === "user" ? (
                    <div className="body">{turn.content}</div>
                  ) : turn.content ? (
                    <AnswerMarkdown className="body" content={turn.content} sources={turn.sources} streaming={!!turn.answering} />
                  ) : turn.answering ? (
                    <div className="body">
                      <span className={styles.typing} role="status" aria-label="The AI coach is writing"><span /><span /><span /></span>
                    </div>
                  ) : null}
                  {turn.trainingId && (
                    <div className={styles.turnActions}>
                      <Link className="button secondary small" href={`/training/${turn.trainingId}`}>Open the drafted session</Link>
                    </div>
                  )}
                  {turn.sources && <SourceList sources={turn.sources} />}
                  {turn.suggestion && (
                    <CurriculumCard
                      suggestion={turn.suggestion}
                      suggestedStart={turn.suggestedStart}
                      answer={turn.saved ? { conversationId, messageId: turn.id } : undefined}
                      curriculumId={turn.curriculumId}
                      draft={drafts[turn.id]}
                      answering={!!turn.answering}
                      saved={turn.saved}
                      canDraft={canDraft}
                      aiReady={capabilities.gemini}
                      teamDefault={teamDefault}
                      onDraft={() => startDraft(
                        { conversationId, messageId: turn.id, teamId: activeConversation?.team_id || teamId },
                        turn.suggestion!,
                      )}
                    />
                  )}
                </article>
              ))}
            </div>

            <ErrorNotice error={sendError} />
            {proposal && (
              <div className="notice info">
                Draft saved as <strong>{proposal.title}</strong> ({proposal.duration_minutes} min, {proposal.training_load} load).{" "}
                <Link href={`/training/${proposal.id}`}>Review, edit and approve it</Link> before it can be scheduled.
              </div>
            )}
            <div className="suggestions" style={{ marginTop: 10 }}>
              {suggestions.map((item) => (
                <button className="chip" type="button" key={item} onClick={() => setDraft(item)} disabled={streaming}>{item}</button>
              ))}
            </div>
            <form
              className="composer"
              onSubmit={(event) => { event.preventDefault(); void send(draft); }}
            >
              <label htmlFor="coach-message" className="sr-only" style={{ position: "absolute", left: -9999 }}>Message</label>
              <textarea
                id="coach-message"
                value={draft}
                rows={2}
                placeholder="Ask about training, matches, the squad or your knowledge base"
                onChange={(event) => setDraft(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && !event.shiftKey) { event.preventDefault(); void send(draft); }
                }}
                disabled={!capabilities.gemini}
              />
              {streaming ? (
                <button className="button secondary" type="button" onClick={() => abort.current?.abort()}>Stop</button>
              ) : (
                <button className="button" type="submit" disabled={!draft.trim() || !capabilities.gemini}>Send</button>
              )}
            </form>
          </section>

          <aside className="card">
            <h2>Context</h2>
            <div className="stack" style={{ marginTop: 8 }}>
              <div>
                <p className="muted small">Active team</p>
                <strong>{team?.name}</strong>
                <div className="small muted">{team?.age_group}{team?.formation ? ` · ${team.formation}` : ""}</div>
              </div>
              <div>
                <p className="muted small">Next events</p>
                {upcoming.isLoading && <span className="loading">Loading…</span>}
                {(upcoming.data?.items ?? []).length === 0 && <span className="muted small">Nothing scheduled.</span>}
                {(upcoming.data?.items ?? []).slice(0, 4).map((event) => (
                  <div key={event.id} className="small">{dateTime(event.starts_at, event.timezone)} · {event.title}</div>
                ))}
              </div>
              {tools.length > 0 && (
                <div>
                  <p className="muted small">Data used in this answer</p>
                  <div className="row">{tools.map((tool) => <Badge key={tool}>{tool.replace(/_/g, " ")}</Badge>)}</div>
                </div>
              )}
              {sources.length > 0 && (
                <div>
                  <p className="muted small">Knowledge sources</p>
                  <div className="stack">
                    {sources.map((citation) => (
                      <Link key={citation.id} href={`/knowledge/${citation.document_id}`} className="small">{citation.title} · page {citation.page}</Link>
                    ))}
                  </div>
                </div>
              )}
              <p className="muted small">
                The assistant drafts and analyses. It never schedules, edits or deletes anything on its own.
              </p>
            </div>
          </aside>
        </div>
      </RequireTeam>
      {activeConversation && <p className="muted small">Conversation: {activeConversation.title}</p>}
    </>
  );
}
