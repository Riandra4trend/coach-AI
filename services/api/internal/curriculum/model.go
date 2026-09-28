package curriculum

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/rag"
)

// Limits keep one curriculum readable on a phone and bounded in storage. Coach input over a
// limit is rejected with the field named; model output over a limit is trimmed.
const (
	titleMax           = 200
	descriptionMax     = 4000
	objectiveMax       = 300
	objectivesMax      = 20
	focusMax           = 1000
	outlineTitleMax    = 200
	outlineGoalMax     = 1000
	outlinesMax        = 30
	assessmentMax      = 2000
	indicatorMax       = 300
	indicatorsMax      = 12
	notesMax           = 2000
	rationaleMax       = 4000
	blocksMax          = 60
	spanMaxDays        = 371
	dateLayout         = "2006-01-02"
	statusDraft        = "DRAFT"
	statusActive       = "ACTIVE"
	statusCompleted    = "COMPLETED"
	statusArchived     = "ARCHIVED"
	originAI           = "AI_GENERATED"
	originCoach        = "COACH_CREATED"
	defaultPerWeek     = 2
	maxSessionsPerWeek = 7
)

var loads = map[string]bool{"LOW": true, "MEDIUM": true, "HIGH": true, "RECOVERY": true}

// Outline is one planned session inside a block, before a full training plan exists for it.
type Outline struct {
	Title        string `json:"title"`
	Objective    string `json:"objective"`
	TrainingLoad string `json:"training_load"`
}

// LinkedSession is a training session attached to a block, with its calendar slot if any.
type LinkedSession struct {
	ID              string     `json:"id"`
	BlockID         string     `json:"block_id"`
	Title           string     `json:"title"`
	Status          string     `json:"status"`
	TrainingLoad    string     `json:"training_load"`
	DurationMinutes int        `json:"duration_minutes"`
	OutlineIndex    *int       `json:"outline_index"`
	EventID         *string    `json:"event_id"`
	ScheduledAt     *time.Time `json:"scheduled_at"`
	LinkedAt        time.Time  `json:"linked_at"`
	// Version is the training session's version, which approving it must quote.
	Version int `json:"version"`
}

type Block struct {
	ID                 string          `json:"id"`
	Sequence           int             `json:"sequence"`
	Title              string          `json:"title"`
	StartDate          string          `json:"start_date"`
	EndDate            string          `json:"end_date"`
	TechnicalFocus     string          `json:"technical_focus"`
	TacticalFocus      string          `json:"tactical_focus"`
	PhysicalFocus      string          `json:"physical_focus"`
	PsychologicalFocus string          `json:"psychological_focus"`
	SocialFocus        string          `json:"social_focus"`
	SessionOutlines    []Outline       `json:"session_outlines"`
	Assessment         string          `json:"assessment"`
	SuccessIndicators  []string        `json:"success_indicators"`
	Sessions           []LinkedSession `json:"sessions"`
}

type Curriculum struct {
	ID                    string     `json:"id"`
	OrganizationID        string     `json:"organization_id"`
	TeamID                string     `json:"team_id"`
	Title                 string     `json:"title"`
	Description           string     `json:"description"`
	Status                string     `json:"status"`
	Origin                string     `json:"origin"`
	StartDate             string     `json:"start_date"`
	EndDate               string     `json:"end_date"`
	DevelopmentObjectives []string   `json:"development_objectives"`
	Focus                 string     `json:"focus"`
	Rationale             string     `json:"rationale"`
	Notes                 string     `json:"notes"`
	SessionsPerWeek       int        `json:"sessions_per_week"`
	Version               int        `json:"version"`
	CreatedBy             *string    `json:"created_by"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
	ApprovedBy            *string    `json:"approved_by"`
	ApprovedAt            *time.Time `json:"approved_at"`
	ApprovedVersion       *int       `json:"approved_version"`
	BlockCount            int        `json:"block_count"`
	SessionCount          int        `json:"session_count"`
}

// Detail is one curriculum as the coach reviews it.
type Detail struct {
	Curriculum
	Blocks    []Block        `json:"blocks"`
	Citations []rag.Citation `json:"citations"`
}

// generated is a new AI draft plus what the coach should know about how it was produced.
type generated struct {
	Detail
	Warnings []string `json:"warnings"`
}

const curriculumColumns = `c.id::text,c.organization_id::text,c.team_id::text,c.title,c.description,c.status,c.origin,
 c.start_date::text,c.end_date::text,c.development_objectives,c.focus,c.rationale,c.notes,c.sessions_per_week,c.version,
 c.created_by::text,c.created_at,c.updated_at,c.approved_by::text,c.approved_at,c.approved_version`

// countColumns cannot share a row-locking query, so list reads add them separately.
const countColumns = `,(SELECT count(*)::int FROM curriculum_blocks b WHERE b.organization_id=c.organization_id AND b.curriculum_id=c.id),
 (SELECT count(*)::int FROM curriculum_session_templates l JOIN curriculum_blocks b ON b.organization_id=l.organization_id AND b.id=l.block_id
  WHERE l.organization_id=c.organization_id AND b.curriculum_id=c.id)`

func scanCurriculum(row pgx.Row, extra ...any) (Curriculum, error) {
	var c Curriculum
	var objectives []byte
	targets := []any{&c.ID, &c.OrganizationID, &c.TeamID, &c.Title, &c.Description, &c.Status, &c.Origin,
		&c.StartDate, &c.EndDate, &objectives, &c.Focus, &c.Rationale, &c.Notes, &c.SessionsPerWeek, &c.Version,
		&c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &c.ApprovedBy, &c.ApprovedAt, &c.ApprovedVersion}
	if err := row.Scan(append(targets, extra...)...); err != nil {
		return Curriculum{}, err
	}
	c.DevelopmentObjectives = decodeStrings(objectives)
	return c, nil
}

func decodeStrings(raw []byte) []string {
	items := []string{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &items)
	}
	if items == nil {
		items = []string{}
	}
	return items
}

func decodeOutlines(raw []byte) []Outline {
	items := []Outline{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &items)
	}
	if items == nil {
		items = []Outline{}
	}
	return items
}

// loadCurriculum reads by organization and identifier, then checks the caller may see its team.
func loadCurriculum(ctx context.Context, tx pgx.Tx, id string, lock bool) (Curriculum, error) {
	p := auth.Current(ctx)
	if !auth.ValidID(id) {
		return Curriculum{}, fail(400, "Invalid curriculum identifier.")
	}
	query := `SELECT ` + curriculumColumns + ` FROM curricula c WHERE c.organization_id=$1 AND c.id=$2`
	if lock {
		query += " FOR UPDATE"
	}
	c, err := scanCurriculum(tx.QueryRow(ctx, query, p.OrganizationID, id))
	if err != nil {
		return Curriculum{}, err
	}
	return c, auth.CheckTeam(ctx, tx, c.TeamID)
}

// editable refuses changes to finished plans, which are kept as the team's history.
func editable(c Curriculum) error {
	if c.Status == statusCompleted || c.Status == statusArchived {
		return fail(409, "Completed and archived curricula are kept as history. Create a new curriculum to plan further.")
	}
	return nil
}

func loadBlocks(ctx context.Context, tx pgx.Tx, orgID, curriculumID string) ([]Block, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,sequence,title,start_date::text,end_date::text,technical_focus,tactical_focus,
	 physical_focus,psychological_focus,social_focus,session_outlines,assessment,success_indicators
	 FROM curriculum_blocks WHERE organization_id=$1 AND curriculum_id=$2 ORDER BY sequence,id`, orgID, curriculumID)
	if err != nil {
		return nil, err
	}
	blocks := make([]Block, 0)
	index := map[string]int{}
	for rows.Next() {
		var b Block
		var outlines, indicators []byte
		if err := rows.Scan(&b.ID, &b.Sequence, &b.Title, &b.StartDate, &b.EndDate, &b.TechnicalFocus, &b.TacticalFocus,
			&b.PhysicalFocus, &b.PsychologicalFocus, &b.SocialFocus, &outlines, &b.Assessment, &indicators); err != nil {
			rows.Close()
			return nil, err
		}
		b.SessionOutlines = decodeOutlines(outlines)
		b.SuccessIndicators = decodeStrings(indicators)
		b.Sessions = []LinkedSession{}
		index[b.ID] = len(blocks)
		blocks = append(blocks, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sessions, err := loadLinkedSessions(ctx, tx, orgID, curriculumID, "")
	if err != nil {
		return nil, err
	}
	for _, session := range sessions {
		if position, ok := index[session.BlockID]; ok {
			blocks[position].Sessions = append(blocks[position].Sessions, session)
		}
	}
	return blocks, nil
}

// loadLinkedSessions returns the sessions linked to a curriculum's blocks, optionally just one.
// A training has at most one non-cancelled calendar event, so the join cannot duplicate rows.
func loadLinkedSessions(ctx context.Context, tx pgx.Tx, orgID, curriculumID, trainingID string) ([]LinkedSession, error) {
	rows, err := tx.Query(ctx, `SELECT t.id::text,l.block_id::text,t.title,t.status,t.training_load,t.duration_minutes,
	 l.outline_index,e.id::text,e.starts_at,l.created_at,t.version
	 FROM curriculum_session_templates l
	 JOIN curriculum_blocks b ON b.organization_id=l.organization_id AND b.id=l.block_id
	 JOIN training_sessions t ON t.organization_id=l.organization_id AND t.id=l.training_id
	 LEFT JOIN calendar_events e ON e.organization_id=t.organization_id AND e.training_id=t.id AND e.status<>'CANCELLED'
	 WHERE l.organization_id=$1 AND b.curriculum_id=$2 AND ($3='' OR l.training_id=NULLIF($3,'')::uuid)
	 ORDER BY b.sequence,l.outline_index NULLS LAST,l.created_at,t.id`, orgID, curriculumID, trainingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]LinkedSession, 0)
	for rows.Next() {
		var item LinkedSession
		if err := rows.Scan(&item.ID, &item.BlockID, &item.Title, &item.Status, &item.TrainingLoad, &item.DurationMinutes,
			&item.OutlineIndex, &item.EventID, &item.ScheduledAt, &item.LinkedAt, &item.Version); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// loadCitations returns only references that still resolve to an active document version.
func loadCitations(ctx context.Context, tx pgx.Tx, orgID, curriculumID string) ([]rag.Citation, error) {
	rows, err := tx.Query(ctx, `SELECT ch.id::text,ch.document_id::text,d.title,ch.section,ch.page,left(ch.chunk_text,700),
	 CASE WHEN ch.organization_id IS NULL THEN 'GLOBAL' ELSE 'ORGANIZATION' END
	 FROM curriculum_source_references r
	 JOIN document_chunks ch ON ch.id=r.chunk_id
	 JOIN knowledge_documents d ON d.id=ch.document_id
	 WHERE r.organization_id=$1 AND r.curriculum_id=$2 AND d.deleted_at IS NULL AND ch.version=d.active_version
	 ORDER BY d.title,ch.chunk_index LIMIT 20`, orgID, curriculumID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]rag.Citation, 0)
	for rows.Next() {
		var item rag.Citation
		if err := rows.Scan(&item.ID, &item.DocumentID, &item.Title, &item.Section, &item.Page, &item.Excerpt, &item.Scope); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadDetail(ctx context.Context, tx pgx.Tx, c Curriculum) (Detail, error) {
	blocks, err := loadBlocks(ctx, tx, c.OrganizationID, c.ID)
	if err != nil {
		return Detail{}, err
	}
	citations, err := loadCitations(ctx, tx, c.OrganizationID, c.ID)
	if err != nil {
		return Detail{}, err
	}
	c.BlockCount, c.SessionCount = len(blocks), 0
	for _, block := range blocks {
		c.SessionCount += len(block.Sessions)
	}
	return Detail{Curriculum: c, Blocks: blocks, Citations: citations}, nil
}

// Dates ----------------------------------------------------------------------

// Calendar dates are held as midnight UTC so day arithmetic never meets a DST transition;
// only turning a date and a clock time into an instant uses the organization's zone.
func parseDate(value, field string) (time.Time, error) {
	parsed, err := time.Parse(dateLayout, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, fail(400, field+" must be a date written as YYYY-MM-DD.")
	}
	return parsed, nil
}

func formatDate(day time.Time) string { return day.Format(dateLayout) }

func dateOf(instant time.Time, location *time.Location) time.Time {
	local := instant.In(location)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func daysBetween(from, to time.Time) int { return int(to.Sub(from).Hours() / 24) }

// humanDate is how dates appear in messages to the coach, e.g. "Tue 6 Oct 2026".
func humanDate(day time.Time) string { return day.Format("Mon 2 Jan 2006") }

func organizationLocation(ctx context.Context, tx pgx.Tx) (*time.Location, error) {
	p := auth.Current(ctx)
	var zone string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM organizations WHERE id=$1`, p.OrganizationID).Scan(&zone); err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" {
		return nil, fail(409, fmt.Sprintf("The organization's time zone %q is not a valid IANA zone. Fix it in Settings.", zone))
	}
	return location, nil
}

var weekdayNames = map[string]time.Weekday{
	"SUNDAY": time.Sunday, "MONDAY": time.Monday, "TUESDAY": time.Tuesday, "WEDNESDAY": time.Wednesday,
	"THURSDAY": time.Thursday, "FRIDAY": time.Friday, "SATURDAY": time.Saturday,
}

func trainingWeekdays(days []string) map[time.Weekday]bool {
	result := map[time.Weekday]bool{}
	for _, day := range days {
		if weekday, ok := weekdayNames[strings.ToUpper(strings.TrimSpace(day))]; ok {
			result[weekday] = true
		}
	}
	return result
}

// defaultSessionsPerWeek follows the team's usual rhythm, which is what a coach expects when
// they do not say otherwise.
func defaultSessionsPerWeek(days []string) int {
	count := len(trainingWeekdays(days))
	if count == 0 {
		return defaultPerWeek
	}
	return count
}

// Coach input ----------------------------------------------------------------

type blockInput struct {
	ID                 string    `json:"id"`
	Title              string    `json:"title"`
	StartDate          string    `json:"start_date"`
	EndDate            string    `json:"end_date"`
	TechnicalFocus     string    `json:"technical_focus"`
	TacticalFocus      string    `json:"tactical_focus"`
	PhysicalFocus      string    `json:"physical_focus"`
	PsychologicalFocus string    `json:"psychological_focus"`
	SocialFocus        string    `json:"social_focus"`
	SessionOutlines    []Outline `json:"session_outlines"`
	Assessment         string    `json:"assessment"`
	SuccessIndicators  []string  `json:"success_indicators"`

	start, end time.Time
}

func text(value string, max int, field string, required bool) (string, error) {
	value = strings.TrimSpace(value)
	if required && value == "" {
		return "", fail(400, field+" is required.")
	}
	if len(value) > max {
		return "", fail(400, fmt.Sprintf("%s must be at most %d characters.", field, max))
	}
	return value, nil
}

func cleanList(values []string, maxItems, maxLength int, field string) ([]string, error) {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if len(value) > maxLength {
			return nil, fail(400, fmt.Sprintf("Each of the %s must be at most %d characters.", field, maxLength))
		}
		cleaned = append(cleaned, value)
	}
	if len(cleaned) > maxItems {
		return nil, fail(400, fmt.Sprintf("List at most %d %s.", maxItems, field))
	}
	return cleaned, nil
}

func (b *blockInput) clean(position int) error {
	label := fmt.Sprintf("Block %d", position)
	var err error
	if b.Title, err = text(b.Title, titleMax, label+" title", true); err != nil {
		return err
	}
	if b.start, err = parseDate(b.StartDate, label+" start_date"); err != nil {
		return err
	}
	if b.end, err = parseDate(b.EndDate, label+" end_date"); err != nil {
		return err
	}
	b.StartDate, b.EndDate = formatDate(b.start), formatDate(b.end)
	if b.end.Before(b.start) {
		return fail(400, label+" ends before it starts.")
	}
	for _, field := range []struct {
		value *string
		name  string
	}{
		{&b.TechnicalFocus, "technical focus"}, {&b.TacticalFocus, "tactical focus"}, {&b.PhysicalFocus, "physical focus"},
		{&b.PsychologicalFocus, "psychological focus"}, {&b.SocialFocus, "social focus"},
	} {
		if *field.value, err = text(*field.value, focusMax, label+" "+field.name, false); err != nil {
			return err
		}
	}
	if b.Assessment, err = text(b.Assessment, assessmentMax, label+" assessment", false); err != nil {
		return err
	}
	if b.SuccessIndicators, err = cleanList(b.SuccessIndicators, indicatorsMax, indicatorMax, label+" success indicators"); err != nil {
		return err
	}
	if len(b.SessionOutlines) > outlinesMax {
		return fail(400, fmt.Sprintf("%s may have at most %d session outlines.", label, outlinesMax))
	}
	outlines := make([]Outline, 0, len(b.SessionOutlines))
	for index, outline := range b.SessionOutlines {
		name := fmt.Sprintf("%s outline %d", label, index+1)
		if outline.Title, err = text(outline.Title, outlineTitleMax, name+" title", true); err != nil {
			return err
		}
		if outline.Objective, err = text(outline.Objective, outlineGoalMax, name+" objective", false); err != nil {
			return err
		}
		outline.TrainingLoad = strings.ToUpper(strings.TrimSpace(outline.TrainingLoad))
		if !loads[outline.TrainingLoad] {
			return fail(400, name+" training_load must be LOW, MEDIUM, HIGH or RECOVERY.")
		}
		outlines = append(outlines, outline)
	}
	b.SessionOutlines = outlines
	return nil
}

// validateStructure is the date rule every curriculum keeps: blocks sit inside the curriculum
// and follow each other in sequence without overlapping. Gaps (a break week) are allowed.
func validateStructure(start, end time.Time, blocks []blockInput) error {
	if end.Before(start) {
		return fail(400, "The curriculum's end_date must be on or after its start_date.")
	}
	if daysBetween(start, end)+1 > spanMaxDays {
		return fail(400, "A curriculum can span at most 53 weeks. Split a longer plan into seasons.")
	}
	if len(blocks) > blocksMax {
		return fail(400, fmt.Sprintf("A curriculum can have at most %d blocks.", blocksMax))
	}
	for index, block := range blocks {
		label := fmt.Sprintf("Block %d (%q)", index+1, block.Title)
		if block.start.Before(start) || block.end.After(end) {
			return fail(400, fmt.Sprintf("%s runs %s to %s, outside the curriculum's dates %s to %s.",
				label, block.StartDate, block.EndDate, formatDate(start), formatDate(end)))
		}
		if index > 0 && !block.start.After(blocks[index-1].end) {
			return fail(400, fmt.Sprintf("%s starts on %s, before block %d ends on %s. Blocks must follow each other in order without overlapping.",
				label, block.StartDate, index, blocks[index-1].EndDate))
		}
	}
	return nil
}

func encodeJSON(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		// Only strings and plain structs are encoded here; a failure is a programming error.
		panic(err)
	}
	return raw
}

func insertBlock(ctx context.Context, tx pgx.Tx, orgID, curriculumID, id string, sequence int, b blockInput) error {
	_, err := tx.Exec(ctx, `INSERT INTO curriculum_blocks(id,organization_id,curriculum_id,sequence,title,start_date,end_date,
	 technical_focus,tactical_focus,physical_focus,psychological_focus,social_focus,session_outlines,assessment,success_indicators)
	 VALUES($1,$2,$3,$4,$5,$6::date,$7::date,$8,$9,$10,$11,$12,$13,$14,$15)`,
		id, orgID, curriculumID, sequence, b.Title, b.StartDate, b.EndDate, b.TechnicalFocus, b.TacticalFocus,
		b.PhysicalFocus, b.PsychologicalFocus, b.SocialFocus, encodeJSON(nonNilOutlines(b.SessionOutlines)), b.Assessment,
		encodeJSON(nonNilStrings(b.SuccessIndicators)))
	return err
}

func nonNilOutlines(items []Outline) []Outline {
	if items == nil {
		return []Outline{}
	}
	return items
}

func nonNilStrings(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}
