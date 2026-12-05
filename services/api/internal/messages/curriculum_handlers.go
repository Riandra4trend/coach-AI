package messages

const (
	CurriculumStatusMustBeDraftActiveCompleted                = "status must be DRAFT, ACTIVE, COMPLETED or ARCHIVED."
	CurriculumNewBlocksMustNotCarryID                         = "New blocks must not carry an id."
	CurriculumBlockRefersToBlockThatIs                        = "Block %d refers to a block that is not part of this curriculum."
	CurriculumBlockHasScheduledOrCompletedSessions            = "Block %q has scheduled or completed sessions, so its dates are fixed while the curriculum is active."
	CurriculumBlockHasScheduledOrCompletedSessions2           = "Block %q has scheduled or completed sessions. Unlink them, or cancel their calendar events, before removing the block."
	CurriculumChangingBlocksOrDatesOfActive                   = "Changing the blocks or dates of an active curriculum needs the training:approve permission. Text edits do not."
	CurriculumIncludeVersionYouAreEditing                     = "Include the version you are editing."
	CurriculumThisCurriculumChangedSinceYouOpened             = "This curriculum changed since you opened it. Reload and reapply your edits."
	CurriculumBlockChangedWhileYouWereEditing                 = "A block changed while you were editing. Reload and reapply your edits."
	CurriculumIsAlreadyActiveForThisTeam                      = "%q is already active for this team over these dates. Complete or archive it first."
	CurriculumOnlyDraftCurriculaCanBeApproved                 = "Only draft curricula can be approved. This curriculum is %s."
	CurriculumAddAtLeastOneBlockBefore                        = "Add at least one block before approving this curriculum."
	CurriculumThisCurriculumEndedOnMoveIts                    = "This curriculum ended on %s. Move its dates before approving it."
	CurriculumOnlyActiveCurriculumCanBeCompleted              = "Only an active curriculum can be completed. This curriculum is %s."
	CurriculumArchivingRequiresConfirmedTrue                  = "Archiving requires confirmed=true."
	CurriculumThisCurriculumIsAlreadyArchived                 = "This curriculum is already archived."
	CurriculumArchivingApprovedCurriculumNeedsTrainingApprove = "Archiving an approved curriculum needs the training:approve permission."
	CurriculumIncludeVersionYouReviewed                       = "Include the version you reviewed."
	CurriculumThisCurriculumChangedSinceYouReviewed           = "This curriculum changed since you reviewed it. Reload before continuing."
)
