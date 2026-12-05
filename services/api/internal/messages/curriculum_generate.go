package messages

const (
	CurriculumTeamIDMustBeTeamIdentifier   = "team_id must be a team identifier."
	CurriculumLengthMustBeOneOf2           = "length must be one of 2_WEEKS, 4_WEEKS, 6_WEEKS, 8_WEEKS, 12_WEEKS, HALF_SEASON or FULL_SEASON."
	CurriculumSessionsPerWeekMustBeBetween = "sessions_per_week must be between 1 and 7."
	CurriculumDescribeFocusInFewWordsFor   = "Describe the focus in a few words, for example \"passing and build-up\"."
	CurriculumStartDateMustBeWithinLast    = "start_date must be within the last four weeks or the next year."
	CurriculumDraftFailed                  = "The assistant's curriculum did not pass validation (%s). Nothing was saved. Try again, or narrow the focus."
)
