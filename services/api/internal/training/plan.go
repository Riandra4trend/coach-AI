package training

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/messages"
)

const Schema = `{"type":"object","additionalProperties":false,"required":["title","primary_objective","duration_minutes","training_load","player_count","why_this_session","activities","equipment","success_metrics","source_ids"],"properties":{"title":{"type":"string","minLength":1,"maxLength":200},"primary_objective":{"type":"string","minLength":1,"maxLength":2000},"duration_minutes":{"type":"integer","minimum":10,"maximum":240},"training_load":{"enum":["LOW","MEDIUM","HIGH","RECOVERY"]},"player_count":{"type":"integer","minimum":1,"maximum":60},"why_this_session":{"type":"string","minLength":1,"maxLength":4000},"activities":{"type":"array","minItems":1,"maxItems":30,"items":{"type":"object","additionalProperties":false,"required":["title","duration_minutes","objective","setup","rules","coaching_points","progressions","regressions","equipment"],"properties":{"title":{"type":"string","minLength":1,"maxLength":200},"duration_minutes":{"type":"integer","minimum":1,"maximum":120},"objective":{"type":"string","minLength":1,"maxLength":2000},"setup":{"type":"string","minLength":1,"maxLength":4000},"rules":{"$ref":"#/$defs/strings"},"coaching_points":{"$ref":"#/$defs/strings"},"progressions":{"$ref":"#/$defs/strings"},"regressions":{"$ref":"#/$defs/strings"},"equipment":{"$ref":"#/$defs/equipment"}}}},"equipment":{"$ref":"#/$defs/equipment"},"success_metrics":{"$ref":"#/$defs/strings"},"source_ids":{"type":"array","maxItems":12,"uniqueItems":true,"items":{"type":"string","format":"uuid"}}},"$defs":{"strings":{"type":"array","maxItems":30,"items":{"type":"string","minLength":1,"maxLength":2000}},"equipment":{"type":"array","maxItems":40,"items":{"type":"object","additionalProperties":false,"required":["name","quantity"],"properties":{"name":{"type":"string","minLength":1,"maxLength":100},"quantity":{"type":"integer","minimum":1,"maximum":500}}}}}}`

var planSchema = jsonschema.MustCompileString("training.json", Schema)

type Equipment struct {
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}
type Activity struct {
	Title           string      `json:"title"`
	DurationMinutes int         `json:"duration_minutes"`
	Objective       string      `json:"objective"`
	Setup           string      `json:"setup"`
	Rules           []string    `json:"rules"`
	CoachingPoints  []string    `json:"coaching_points"`
	Progressions    []string    `json:"progressions"`
	Regressions     []string    `json:"regressions"`
	Equipment       []Equipment `json:"equipment"`
}
type Plan struct {
	Title            string      `json:"title"`
	PrimaryObjective string      `json:"primary_objective"`
	DurationMinutes  int         `json:"duration_minutes"`
	TrainingLoad     string      `json:"training_load"`
	PlayerCount      int         `json:"player_count"`
	WhyThisSession   string      `json:"why_this_session"`
	Activities       []Activity  `json:"activities"`
	Equipment        []Equipment `json:"equipment"`
	SuccessMetrics   []string    `json:"success_metrics"`
	SourceIDs        []string    `json:"source_ids"`
}

// invalid is a plan the coach (or the model, on a retry) can fix: a 422 whose message is safe to
// show, unlike a database or deadline error, which stays a server error.
func invalid(message string, cause error) error {
	return apperr.Wrap(apperr.KindValidation, message, cause).WithStatus(http.StatusUnprocessableEntity)
}

func ValidatePlan(raw []byte) error {
	if len(raw) > 128*1024 {
		return invalid(messages.PlanTooLarge, nil)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return invalid(messages.PlanNotJSON, err)
	}
	if err := planSchema.Validate(value); err != nil {
		return invalid(fmt.Sprintf(messages.PlanSchema, describe(err)), nil)
	}
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return invalid(messages.PlanUnreadable, err)
	}
	if strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.PrimaryObjective) == "" || strings.TrimSpace(p.WhyThisSession) == "" {
		return invalid(messages.PlanBlankText, nil)
	}
	total := 0
	inventory := map[string]int{}
	for _, e := range p.Equipment {
		key := strings.ToLower(strings.TrimSpace(e.Name))
		if key == "" || inventory[key] > 0 {
			return invalid(messages.PlanEquipmentNames, nil)
		}
		inventory[key] = e.Quantity
	}
	for _, a := range p.Activities {
		if strings.TrimSpace(a.Title) == "" || strings.TrimSpace(a.Objective) == "" || strings.TrimSpace(a.Setup) == "" {
			return invalid(messages.PlanActivityBlank, nil)
		}
		total += a.DurationMinutes
		used := map[string]bool{}
		for _, e := range a.Equipment {
			key := strings.ToLower(strings.TrimSpace(e.Name))
			if key == "" || used[key] || inventory[key] < e.Quantity {
				return invalid(messages.PlanActivityEquipment, nil)
			}
			used[key] = true
		}
	}
	if total != p.DurationMinutes {
		return invalid(fmt.Sprintf(messages.PlanDuration, total, p.DurationMinutes), nil)
	}
	return nil
}

// Parse is the only supported way to turn untrusted plan JSON into a domain value:
// schema first, then the football rules, then decoding.
func Parse(raw []byte) (Plan, error) {
	if err := ValidatePlan(raw); err != nil {
		return Plan{}, err
	}
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return Plan{}, invalid(messages.PlanUnreadable, err)
	}
	return p, nil
}

// describe turns a schema failure into something a coach can act on. The raw library error
// embeds absolute schema file locations, which are noise for the user and leak server paths.
func describe(err error) string {
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		return err.Error()
	}
	var causes []string
	var walk func(*jsonschema.ValidationError)
	walk = func(node *jsonschema.ValidationError) {
		if len(node.Causes) == 0 {
			location := node.InstanceLocation
			if location == "" {
				location = "the plan"
			}
			causes = append(causes, strings.TrimPrefix(location, "/")+": "+node.Message)
			return
		}
		for _, cause := range node.Causes {
			walk(cause)
		}
	}
	walk(validation)
	if len(causes) == 0 {
		return validation.Message
	}
	if len(causes) > 3 {
		causes = causes[:3]
	}
	return strings.Join(causes, "; ")
}
