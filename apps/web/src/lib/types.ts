export type Items<T> = { items: T[] };
export type Capabilities = { google_login: boolean; gemini: boolean; calendar: boolean; dev_auth: boolean };
export type Organization = { id: string; name: string; timezone: string; role: string };
export type Identity = { user: { id: string; name: string; email: string }; organizations: Organization[]; csrf_token: string; capabilities: Capabilities };
export type Team = {
  id: string; organization_id: string; name: string; age_group: string; level: string;
  season: string; formation: string; philosophy: string; training_days: string[]; duration_minutes: number;
};
export type Player = {
  id: string; organization_id: string; team_id: string; first_name: string; last_name: string;
  date_of_birth: string | null; position: string; dominant_foot: string; shirt_number: number | null;
  status: string; notes: string;
};
export type Equipment = { name: string; quantity: number };
export type Activity = { title: string; duration_minutes: number; objective: string; setup: string; rules: string[]; coaching_points: string[]; progressions: string[]; regressions: string[]; equipment: Equipment[] };
export type TrainingPlan = {
  title: string; primary_objective: string; duration_minutes: number; training_load: "LOW" | "MEDIUM" | "HIGH" | "RECOVERY";
  player_count: number; why_this_session: string; activities: Activity[]; equipment: Equipment[]; success_metrics: string[]; source_ids: string[];
};
export type Training = {
  id: string; organization_id: string; team_id: string; title: string; primary_objective: string;
  duration_minutes: number; training_load: string; player_count: number; origin: string;
  status: "DRAFT" | "APPROVED" | "SCHEDULED" | "COMPLETED" | "CANCELLED" | "ARCHIVED";
  plan: TrainingPlan; version: number; created_at: string; updated_at: string;
  feedback?: TrainingFeedback[];
};
export type TrainingFeedback = { id: string; attendance: number; actual_duration: number; rpe: number; objective_achieved: boolean; notes: string; created_at: string };
export type Facility = { id: string; name: string; location: string; capacity: number };
export type Inventory = Equipment & { id: string; condition: string; location: string };
export type CalendarEvent = {
  id: string; team_id: string; training_id: string | null; facility_id: string | null; title: string;
  event_type: string; starts_at: string; ends_at: string; timezone: string; location: string;
  description: string; status: string; version: number;
  warnings?: { name: string; required: number; available: number }[];
};
export type Dashboard = { teams: number; players: number; training_sessions: number; upcoming_events: CalendarEvent[]; recent_training: Training[] };
export type Citation = { id: string; document_id: string; title: string; section: string; page: number; excerpt: string; score: number; scope?: string };
export type KnowledgeDocument = { id: string; scope: "GLOBAL" | "ORGANIZATION"; title: string; filename: string; source: string; status: string; error: string; chunk_count: number; active_version: number; created_at: string; updated_at: string; chunks?: Chunk[] };
export type Chunk = { id: string; chunk_index: number; title: string; section: string; page: number; chunk_text: string };
export type Conversation = { id: string; team_id: string; title: string; created_at: string };
export type Context = { team_id: string; sources: Citation[]; entities: unknown[]; intents: string[] };
export type CurriculumLength = "2_WEEKS" | "4_WEEKS" | "6_WEEKS" | "8_WEEKS" | "12_WEEKS" | "HALF_SEASON" | "FULL_SEASON";
/** A multi-week plan the chat hands to the curriculum generator instead of writing it out week by week. */
export type CurriculumSuggestion = {
  length: CurriculumLength; weeks: number; label: string; focus: string; start_date: string;
  /** 0 means the server default from the team's training days. */
  sessions_per_week: number; notes: string;
};
export type Message = {
  id: string; role: string; content: string; created_at: string;
  metadata: {
    sources?: Citation[]; proposal?: Training; training_id?: string; intents?: string[]; tools?: string[]; context?: Context;
    curriculum_suggestion?: CurriculumSuggestion; curriculum_id?: string;
  };
};
export type CalendarConnection = { configured: boolean; connected: boolean; calendar_id: string; status: string; error: string; last_synced_at: string | null };
export type Notification = { id: string; title: string; body: string; href: string; read_at: string | null; created_at: string };
