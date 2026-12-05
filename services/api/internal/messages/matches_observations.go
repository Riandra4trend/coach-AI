package messages

const (
	MatchesMustBeValidIdentifier                   = "%s must be a valid identifier."
	MatchesTeamIDMustBeValidTeam                   = "team_id must be a valid team identifier."
	MatchesCategoryMustBeTechnicalTacticalPhysical = "Category must be TECHNICAL, TACTICAL, PHYSICAL, PSYCHOLOGICAL, SOCIAL or GENERAL."
	MatchesSeverityMustBeLowNormalOr               = "Severity must be LOW, NORMAL or HIGH."
	MatchesWriteObservationIn3To2000               = "Write the observation in 3 to 2000 characters."
	MatchesEachTagMustBeAtMost                     = "Each tag must be at most 40 characters."
	MatchesUseAtMost12Tags                         = "Use at most 12 tags."
	MatchesLinkedDoesNotBelongToThis               = "The linked %s does not belong to this team."
	MatchesInvalidObservationIdentifier            = "Invalid observation identifier."
	MatchesOnlyCoachWhoWroteThisObservation        = "Only the coach who wrote this observation, or staff who manage the team, can delete it."
)
