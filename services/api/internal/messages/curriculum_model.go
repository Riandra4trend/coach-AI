package messages

const (
	CurriculumInvalidCurriculumIdentifier          = "Invalid curriculum identifier."
	CurriculumCompletedAndArchivedCurriculaAreKept = "Completed and archived curricula are kept as history. Create a new curriculum to plan further."
	CurriculumMustBeDateWrittenAsYyyy              = "%s must be a date written as YYYY-MM-DD."
	CurriculumOrganizationSTimeZoneIsNot           = "The organization's time zone %q is not a valid IANA zone. Fix it in Settings."
	CurriculumIsRequired                           = "%s is required."
	CurriculumMustBeAtMostCharacters               = "%s must be at most %d characters."
	CurriculumEachOfMustBeAtMost                   = "Each of the %s must be at most %d characters."
	CurriculumListAtMost                           = "List at most %d %s."
	CurriculumEndsBeforeItStarts                   = "%s ends before it starts."
	CurriculumMayHaveAtMostSessionOutlines         = "%s may have at most %d session outlines."
	CurriculumTrainingLoadMustBeLowMedium          = "%s training_load must be LOW, MEDIUM, HIGH or RECOVERY."
	CurriculumCurriculumSEndDateMustBe             = "The curriculum's end_date must be on or after its start_date."
	CurriculumCurriculumCanSpanAtMost53            = "A curriculum can span at most 53 weeks. Split a longer plan into seasons."
	CurriculumCurriculumCanHaveAtMostBlocks        = "A curriculum can have at most %d blocks."
	CurriculumRunsToOutsideCurriculumSDates        = "%s runs %s to %s, outside the curriculum's dates %s to %s."
	CurriculumStartsOnBeforeBlockEndsOn            = "%s starts on %s, before block %d ends on %s. Blocks must follow each other in order without overlapping."
)
