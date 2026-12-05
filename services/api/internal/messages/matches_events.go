package messages

const (
	MatchesMinuteMustBeBetween0And        = "Minute must be between 0 and 150."
	MatchesPeriodMustBeFirstHalfSecond    = "Period must be FIRST_HALF, SECOND_HALF, EXTRA_TIME_FIRST or EXTRA_TIME_SECOND, or empty."
	MatchesEventTypeMustBeOneOf           = "Event type must be one of: %s."
	MatchesZoneMustBeOneOfOr              = "Zone must be one of: %s, or empty."
	MatchesPlayerIDMustBeValidPlayer      = "player_id must be a valid player identifier."
	MatchesEventNoteMustBeAtMost          = "An event note must be at most 280 characters."
	MatchesThisMatchIsEventsAreRecorded   = "This match is %s; events are recorded for matches that are scheduled or completed."
	MatchesThisMatchHasNotKickedOff       = "This match has not kicked off yet. Tag events from kick-off onwards, or check the kick-off time."
	MatchesThisMatchAlreadyHoldsMaximumOf = "This match already holds the maximum of 600 events."
	MatchesPlayerMustBelongToThisMatch    = "The player must belong to this match's team."
	MatchesInvalidEventIdentifier         = "Invalid event identifier."
)
