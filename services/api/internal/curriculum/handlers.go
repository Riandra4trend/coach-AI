package curriculum

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	teamID := r.URL.Query().Get("team_id")
	status := r.URL.Query().Get("status")
	switch status {
	case "", statusDraft, statusActive, statusCompleted, statusArchived:
	default:
		respond(w, r, fail(400, "status must be DRAFT, ACTIVE, COMPLETED or ARCHIVED."))
		return
	}
	p := auth.Current(r.Context())
	items := make([]Curriculum, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT `+curriculumColumns+countColumns+` FROM curricula c
		 WHERE c.organization_id=$1 AND c.team_id=$2 AND ($3='' OR c.status=$3)
		 ORDER BY CASE c.status WHEN 'ACTIVE' THEN 0 WHEN 'DRAFT' THEN 1 WHEN 'COMPLETED' THEN 2 ELSE 3 END,
		  c.start_date DESC,c.created_at DESC,c.id LIMIT 100`, p.OrganizationID, teamID, status)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Curriculum
			var blocks, sessions int
			item, err = scanCurriculum(rows, &blocks, &sessions)
			if err != nil {
				return err
			}
			item.BlockCount, item.SessionCount = blocks, sessions
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	var detail Detail
	if s.run(w, r, func(tx pgx.Tx) error {
		c, err := loadCurriculum(r.Context(), tx, chi.URLParam(r, "curriculum"), false)
		if err != nil {
			return err
		}
		detail, err = loadDetail(r.Context(), tx, c)
		return err
	}) {
		httpx.JSON(w, 200, detail)
	}
}

type createInput struct {
	TeamID                string       `json:"team_id"`
	Title                 string       `json:"title"`
	Description           string       `json:"description"`
	StartDate             string       `json:"start_date"`
	EndDate               string       `json:"end_date"`
	DevelopmentObjectives []string     `json:"development_objectives"`
	SessionsPerWeek       int          `json:"sessions_per_week"`
	Focus                 string       `json:"focus"`
	Notes                 string       `json:"notes"`
	Blocks                []blockInput `json:"blocks"`

	start, end time.Time
}

// clean validates everything that does not need the database.
func (in *createInput) clean() error {
	var err error
	if !auth.ValidID(in.TeamID) {
		return fail(400, "team_id must be a team identifier.")
	}
	if in.Title, err = text(in.Title, titleMax, "Title", true); err != nil {
		return err
	}
	if in.Description, err = text(in.Description, descriptionMax, "Description", false); err != nil {
		return err
	}
	if in.Focus, err = text(in.Focus, focusMax, "Focus", false); err != nil {
		return err
	}
	if in.Notes, err = text(in.Notes, notesMax, "Notes", false); err != nil {
		return err
	}
	if in.DevelopmentObjectives, err = cleanList(in.DevelopmentObjectives, objectivesMax, objectiveMax, "development objectives"); err != nil {
		return err
	}
	if in.SessionsPerWeek < 0 || in.SessionsPerWeek > maxSessionsPerWeek {
		return fail(400, "sessions_per_week must be between 1 and 7.")
	}
	if in.start, err = parseDate(in.StartDate, "start_date"); err != nil {
		return err
	}
	if in.end, err = parseDate(in.EndDate, "end_date"); err != nil {
		return err
	}
	in.StartDate, in.EndDate = formatDate(in.start), formatDate(in.end)
	for index := range in.Blocks {
		if in.Blocks[index].ID != "" {
			return fail(400, "New blocks must not carry an id.")
		}
		if err := in.Blocks[index].clean(index + 1); err != nil {
			return err
		}
	}
	return validateStructure(in.start, in.end, in.Blocks)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var in createInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	var detail Detail
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, in.TeamID); err != nil {
			return err
		}
		if in.SessionsPerWeek == 0 {
			var days []string
			if err := tx.QueryRow(r.Context(), `SELECT training_days FROM teams WHERE organization_id=$1 AND id=$2`,
				p.OrganizationID, in.TeamID).Scan(&days); err != nil {
				return err
			}
			in.SessionsPerWeek = defaultSessionsPerWeek(days)
		}
		id := store.NewID()
		if _, err := tx.Exec(r.Context(), `INSERT INTO curricula(id,organization_id,team_id,title,description,start_date,end_date,
		 status,development_objectives,origin,focus,notes,sessions_per_week,created_by)
		 VALUES($1,$2,$3,$4,$5,$6::date,$7::date,'DRAFT',$8,'COACH_CREATED',$9,$10,$11,$12)`,
			id, p.OrganizationID, in.TeamID, in.Title, in.Description, in.StartDate, in.EndDate,
			encodeJSON(nonNilStrings(in.DevelopmentObjectives)), in.Focus, in.Notes, in.SessionsPerWeek, p.UserID); err != nil {
			return err
		}
		for index, block := range in.Blocks {
			if err := insertBlock(r.Context(), tx, p.OrganizationID, id, store.NewID(), index+1, block); err != nil {
				return err
			}
		}
		if err := audit(r.Context(), tx, "curriculum.created", "curriculum", id, map[string]any{"origin": originCoach, "blocks": len(in.Blocks)}); err != nil {
			return err
		}
		c, err := loadCurriculum(r.Context(), tx, id, false)
		if err != nil {
			return err
		}
		detail, err = loadDetail(r.Context(), tx, c)
		return err
	}) {
		httpx.JSON(w, 201, detail)
	}
}

// Editing ---------------------------------------------------------------------

type patchInput struct {
	Version               int           `json:"version"`
	Title                 *string       `json:"title"`
	Description           *string       `json:"description"`
	StartDate             *string       `json:"start_date"`
	EndDate               *string       `json:"end_date"`
	DevelopmentObjectives *[]string     `json:"development_objectives"`
	SessionsPerWeek       *int          `json:"sessions_per_week"`
	Focus                 *string       `json:"focus"`
	Rationale             *string       `json:"rationale"`
	Notes                 *string       `json:"notes"`
	Blocks                *[]blockInput `json:"blocks"`
}

// editPlan is the fully merged and validated state a PATCH asks for.
type editPlan struct {
	curriculum Curriculum
	start, end time.Time
	blocks     []blockInput
	replace    bool
	removed    []Block
	structural bool
}

// planEdit merges a PATCH into the current state and applies the lifecycle rules:
//   - DRAFT: every field and the block list may change.
//   - ACTIVE: text may change with training:write. Adding, removing or reordering blocks and
//     moving dates changes what was approved, so it needs training:approve.
//   - A block with scheduled or completed sessions cannot be removed, and while the curriculum
//     is ACTIVE its dates are fixed, so the calendar never disagrees with the plan.
//   - COMPLETED and ARCHIVED curricula are read-only history.
func planEdit(p auth.Principal, current Curriculum, existing []Block, in patchInput) (editPlan, error) {
	if err := editable(current); err != nil {
		return editPlan{}, err
	}
	next := current
	var err error
	if in.Title != nil {
		if next.Title, err = text(*in.Title, titleMax, "Title", true); err != nil {
			return editPlan{}, err
		}
	}
	if in.Description != nil {
		if next.Description, err = text(*in.Description, descriptionMax, "Description", false); err != nil {
			return editPlan{}, err
		}
	}
	if in.Focus != nil {
		if next.Focus, err = text(*in.Focus, focusMax, "Focus", false); err != nil {
			return editPlan{}, err
		}
	}
	if in.Rationale != nil {
		if next.Rationale, err = text(*in.Rationale, rationaleMax, "Rationale", false); err != nil {
			return editPlan{}, err
		}
	}
	if in.Notes != nil {
		if next.Notes, err = text(*in.Notes, notesMax, "Notes", false); err != nil {
			return editPlan{}, err
		}
	}
	if in.DevelopmentObjectives != nil {
		if next.DevelopmentObjectives, err = cleanList(*in.DevelopmentObjectives, objectivesMax, objectiveMax, "development objectives"); err != nil {
			return editPlan{}, err
		}
	}
	if in.SessionsPerWeek != nil {
		if *in.SessionsPerWeek < 1 || *in.SessionsPerWeek > maxSessionsPerWeek {
			return editPlan{}, fail(400, "sessions_per_week must be between 1 and 7.")
		}
		next.SessionsPerWeek = *in.SessionsPerWeek
	}
	if in.StartDate != nil {
		next.StartDate = *in.StartDate
	}
	if in.EndDate != nil {
		next.EndDate = *in.EndDate
	}
	plan := editPlan{curriculum: next}
	if plan.start, err = parseDate(next.StartDate, "start_date"); err != nil {
		return editPlan{}, err
	}
	if plan.end, err = parseDate(next.EndDate, "end_date"); err != nil {
		return editPlan{}, err
	}
	plan.curriculum.StartDate, plan.curriculum.EndDate = formatDate(plan.start), formatDate(plan.end)
	plan.structural = plan.curriculum.StartDate != current.StartDate || plan.curriculum.EndDate != current.EndDate

	byID := map[string]Block{}
	for _, block := range existing {
		byID[block.ID] = block
	}
	if in.Blocks == nil {
		// Unchanged blocks must still fit any new curriculum dates.
		for _, block := range existing {
			plan.blocks = append(plan.blocks, asInput(block))
		}
	} else {
		plan.replace = true
		plan.blocks = *in.Blocks
		kept := map[string]bool{}
		for index := range plan.blocks {
			block := &plan.blocks[index]
			if block.ID != "" {
				previous, ok := byID[block.ID]
				if !ok || kept[block.ID] {
					return editPlan{}, fail(400, fmt.Sprintf("Block %d refers to a block that is not part of this curriculum.", index+1))
				}
				kept[block.ID] = true
				if previous.Sequence != index+1 {
					plan.structural = true
				}
			} else {
				plan.structural = true
			}
			if err := block.clean(index + 1); err != nil {
				return editPlan{}, err
			}
			if block.ID != "" {
				previous := byID[block.ID]
				if previous.StartDate != block.StartDate || previous.EndDate != block.EndDate {
					plan.structural = true
					if current.Status == statusActive && locked(previous) {
						return editPlan{}, fail(409, fmt.Sprintf("Block %q has scheduled or completed sessions, so its dates are fixed while the curriculum is active.", previous.Title))
					}
				}
			}
		}
		for _, block := range existing {
			if kept[block.ID] {
				continue
			}
			plan.structural = true
			if locked(block) {
				return editPlan{}, fail(409, fmt.Sprintf("Block %q has scheduled or completed sessions. Unlink them, or cancel their calendar events, before removing the block.", block.Title))
			}
			plan.removed = append(plan.removed, block)
		}
	}
	if current.Status == statusActive && plan.structural && !auth.HasPermission(p, "training:approve") {
		return editPlan{}, fail(403, "Changing the blocks or dates of an active curriculum needs the training:approve permission. Text edits do not.")
	}
	if err := validateStructure(plan.start, plan.end, plan.blocks); err != nil {
		return editPlan{}, err
	}
	return plan, nil
}

func locked(block Block) bool {
	for _, session := range block.Sessions {
		if session.Status == "SCHEDULED" || session.Status == "COMPLETED" {
			return true
		}
	}
	return false
}

func asInput(block Block) blockInput {
	start, _ := time.Parse(dateLayout, block.StartDate)
	end, _ := time.Parse(dateLayout, block.EndDate)
	return blockInput{
		ID: block.ID, Title: block.Title, StartDate: block.StartDate, EndDate: block.EndDate,
		TechnicalFocus: block.TechnicalFocus, TacticalFocus: block.TacticalFocus, PhysicalFocus: block.PhysicalFocus,
		PsychologicalFocus: block.PsychologicalFocus, SocialFocus: block.SocialFocus, SessionOutlines: block.SessionOutlines,
		Assessment: block.Assessment, SuccessIndicators: block.SuccessIndicators, start: start, end: end,
	}
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	var in patchInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version < 1 {
		respond(w, r, fail(400, "Include the version you are editing."))
		return
	}
	p := auth.Current(r.Context())
	var detail Detail
	if s.run(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		current, err := loadCurriculum(ctx, tx, chi.URLParam(r, "curriculum"), true)
		if err != nil {
			return err
		}
		if current.Version != in.Version {
			return fail(409, "This curriculum changed since you opened it. Reload and reapply your edits.")
		}
		existing, err := loadBlocks(ctx, tx, p.OrganizationID, current.ID)
		if err != nil {
			return err
		}
		plan, err := planEdit(p, current, existing, in)
		if err != nil {
			return err
		}
		next := plan.curriculum
		if current.Status == statusActive && plan.structural {
			if err := checkActiveOverlap(ctx, tx, current, next.StartDate, next.EndDate); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE curricula SET title=$3,description=$4,start_date=$5::date,end_date=$6::date,
		 development_objectives=$7,sessions_per_week=$8,focus=$9,rationale=$10,notes=$11,version=version+1,updated_at=now()
		 WHERE organization_id=$1 AND id=$2 AND version=$12`, p.OrganizationID, current.ID, next.Title, next.Description,
			next.StartDate, next.EndDate, encodeJSON(nonNilStrings(next.DevelopmentObjectives)), next.SessionsPerWeek,
			next.Focus, next.Rationale, next.Notes, in.Version); err != nil {
			return err
		}
		if plan.replace {
			if err := replaceBlocks(ctx, tx, p.OrganizationID, current.ID, plan); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, "curriculum.updated", "curriculum", current.ID, map[string]any{
			"version": current.Version + 1, "structural": plan.structural, "removed_blocks": len(plan.removed),
		}); err != nil {
			return err
		}
		updated, err := loadCurriculum(ctx, tx, current.ID, false)
		if err != nil {
			return err
		}
		detail, err = loadDetail(ctx, tx, updated)
		return err
	}) {
		httpx.JSON(w, 200, detail)
	}
}

// replaceBlocks writes the edited block list. Sequences are moved out of the way first because
// (curriculum, sequence) is unique and a reorder would otherwise collide with itself.
func replaceBlocks(ctx context.Context, tx pgx.Tx, orgID, curriculumID string, plan editPlan) error {
	for _, block := range plan.removed {
		if _, err := tx.Exec(ctx, `DELETE FROM curriculum_session_templates WHERE organization_id=$1 AND block_id=$2`, orgID, block.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM curriculum_blocks WHERE organization_id=$1 AND curriculum_id=$2 AND id=$3`, orgID, curriculumID, block.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE curriculum_blocks SET sequence=sequence+100000 WHERE organization_id=$1 AND curriculum_id=$2`, orgID, curriculumID); err != nil {
		return err
	}
	for index, block := range plan.blocks {
		if block.ID == "" {
			if err := insertBlock(ctx, tx, orgID, curriculumID, store.NewID(), index+1, block); err != nil {
				return err
			}
			continue
		}
		tag, err := tx.Exec(ctx, `UPDATE curriculum_blocks SET sequence=$4,title=$5,start_date=$6::date,end_date=$7::date,
		 technical_focus=$8,tactical_focus=$9,physical_focus=$10,psychological_focus=$11,social_focus=$12,
		 session_outlines=$13,assessment=$14,success_indicators=$15
		 WHERE organization_id=$1 AND curriculum_id=$2 AND id=$3`, orgID, curriculumID, block.ID, index+1, block.Title,
			block.StartDate, block.EndDate, block.TechnicalFocus, block.TacticalFocus, block.PhysicalFocus,
			block.PsychologicalFocus, block.SocialFocus, encodeJSON(nonNilOutlines(block.SessionOutlines)), block.Assessment,
			encodeJSON(nonNilStrings(block.SuccessIndicators)))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fail(409, "A block changed while you were editing. Reload and reapply your edits.")
		}
		// A link to an outline that no longer exists stays linked to the block, just not to an outline.
		if _, err := tx.Exec(ctx, `UPDATE curriculum_session_templates SET outline_index=NULL
		 WHERE organization_id=$1 AND block_id=$2 AND outline_index>=$3`, orgID, block.ID, len(block.SessionOutlines)); err != nil {
			return err
		}
	}
	return nil
}

// checkActiveOverlap names the other active plan; the exclusion constraint is the race guard.
func checkActiveOverlap(ctx context.Context, tx pgx.Tx, c Curriculum, start, end string) error {
	var title string
	err := tx.QueryRow(ctx, `SELECT title FROM curricula WHERE organization_id=$1 AND team_id=$2 AND status='ACTIVE' AND id<>$3
	 AND daterange(start_date,end_date,'[]') && daterange($4::date,$5::date,'[]') ORDER BY start_date LIMIT 1`,
		c.OrganizationID, c.TeamID, c.ID, start, end).Scan(&title)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return fail(409, fmt.Sprintf("%q is already active for this team over these dates. Complete or archive it first.", title))
}

// Lifecycle --------------------------------------------------------------------

type versionInput struct {
	Version int `json:"version"`
}

// approve is the coach's explicit decision, bound to the version they reviewed so an edit made
// in another tab cannot inherit the approval.
func (s *Service) approve(w http.ResponseWriter, r *http.Request) {
	var in versionInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p := auth.Current(r.Context())
	s.transition(w, r, in.Version, func(ctx context.Context, tx pgx.Tx, c Curriculum) error {
		if c.Status != statusDraft {
			return fail(409, "Only draft curricula can be approved. This curriculum is "+c.Status+".")
		}
		var blocks int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM curriculum_blocks WHERE organization_id=$1 AND curriculum_id=$2`,
			c.OrganizationID, c.ID).Scan(&blocks); err != nil {
			return err
		}
		if blocks == 0 {
			return fail(409, "Add at least one block before approving this curriculum.")
		}
		location, err := organizationLocation(ctx, tx)
		if err != nil {
			return err
		}
		end, err := parseDate(c.EndDate, "end_date")
		if err != nil {
			return err
		}
		if end.Before(dateOf(s.now(), location)) {
			return fail(409, fmt.Sprintf("This curriculum ended on %s. Move its dates before approving it.", humanDate(end)))
		}
		if err := checkActiveOverlap(ctx, tx, c, c.StartDate, c.EndDate); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE curricula SET status='ACTIVE',approved_by=$3,approved_at=now(),approved_version=$4,
		 version=version+1,updated_at=now() WHERE organization_id=$1 AND id=$2 AND version=$4`,
			c.OrganizationID, c.ID, p.UserID, in.Version); err != nil {
			return err
		}
		return audit(ctx, tx, "curriculum.approved", "curriculum", c.ID, map[string]any{"approved_version": in.Version, "version": in.Version + 1})
	})
}

func (s *Service) complete(w http.ResponseWriter, r *http.Request) {
	var in versionInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	s.transition(w, r, in.Version, func(ctx context.Context, tx pgx.Tx, c Curriculum) error {
		if c.Status != statusActive {
			return fail(409, "Only an active curriculum can be completed. This curriculum is "+c.Status+".")
		}
		if _, err := tx.Exec(ctx, `UPDATE curricula SET status='COMPLETED',version=version+1,updated_at=now()
		 WHERE organization_id=$1 AND id=$2 AND version=$3`, c.OrganizationID, c.ID, in.Version); err != nil {
			return err
		}
		return audit(ctx, tx, "curriculum.completed", "curriculum", c.ID, map[string]any{"version": in.Version + 1})
	})
}

func (s *Service) archive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version   int  `json:"version"`
		Confirmed bool `json:"confirmed"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !in.Confirmed {
		respond(w, r, fail(400, "Archiving requires confirmed=true."))
		return
	}
	p := auth.Current(r.Context())
	s.transition(w, r, in.Version, func(ctx context.Context, tx pgx.Tx, c Curriculum) error {
		switch c.Status {
		case statusArchived:
			return fail(409, "This curriculum is already archived.")
		case statusActive, statusCompleted:
			if !auth.HasPermission(p, "training:approve") {
				return fail(403, "Archiving an approved curriculum needs the training:approve permission.")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE curricula SET status='ARCHIVED',version=version+1,updated_at=now()
		 WHERE organization_id=$1 AND id=$2 AND version=$3`, c.OrganizationID, c.ID, in.Version); err != nil {
			return err
		}
		return audit(ctx, tx, "curriculum.archived", "curriculum", c.ID, map[string]any{"previous_status": c.Status, "version": in.Version + 1})
	})
}

// transition runs a version-checked lifecycle change and answers with the updated curriculum.
func (s *Service) transition(w http.ResponseWriter, r *http.Request, version int, change func(ctx context.Context, tx pgx.Tx, c Curriculum) error) {
	if version < 1 {
		respond(w, r, fail(400, "Include the version you reviewed."))
		return
	}
	var detail Detail
	if s.run(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		c, err := loadCurriculum(ctx, tx, chi.URLParam(r, "curriculum"), true)
		if err != nil {
			return err
		}
		if c.Version != version {
			return fail(409, "This curriculum changed since you reviewed it. Reload before continuing.")
		}
		if err := change(ctx, tx, c); err != nil {
			return err
		}
		updated, err := loadCurriculum(ctx, tx, c.ID, false)
		if err != nil {
			return err
		}
		detail, err = loadDetail(ctx, tx, updated)
		return err
	}) {
		httpx.JSON(w, 200, detail)
	}
}
