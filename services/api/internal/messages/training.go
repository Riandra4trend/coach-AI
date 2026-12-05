package messages

const (
	PlanTooLarge          = "The training plan is larger than 128 KiB."
	PlanNotJSON           = "The training plan is not valid JSON."
	PlanUnreadable        = "The training plan could not be read."
	PlanSchema            = "The training plan does not match the required format: %s."
	PlanBlankText         = "The training title, objective and explanation must not be blank."
	PlanEquipmentNames    = "Equipment names must be non-blank and unique."
	PlanActivityBlank     = "Each activity needs a title, an objective and a setup."
	PlanActivityEquipment = "Each activity's equipment must be unique and covered by the session's equipment."
	PlanDuration          = "Activity durations total %d minutes, expected %d."
	PlanSourceInvalid     = "The plan cites an invalid source reference."
	PlanSourceInactive    = "The plan cites a source that is not an active document in this organization."
	TrainingNotEditable   = "This session can no longer be edited. Duplicate it instead."
)
