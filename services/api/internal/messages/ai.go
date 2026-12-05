package messages

const (
	AIUnconfigured        = "The AI assistant is not configured on this server. Ask your administrator to enable it."
	AIBudget              = "This organization has reached its daily AI request budget. It resets at midnight UTC."
	ModelOverloaded       = "Every configured Gemini model is overloaded or over its quota right now (free-tier API keys are hit hardest). Try again in a minute."
	ModelTimeout          = "The assistant took too long to answer. Try again, or ask a narrower question."
	ModelRateLimited      = "Gemini is rate limiting this project right now. Try again shortly."
	ModelKeyRejected      = "Gemini rejected this server's API key. Ask your administrator to check the AI settings."
	ModelMissing          = "The configured Gemini model is not available to this server's API key. Ask your administrator to check the AI settings."
	ModelUnavailable      = "Gemini is temporarily overloaded. Try again in a moment."
	ModelFailed           = "The assistant could not complete this answer. Try again."
	AnswerNotSaved        = "The answer could not be saved to this conversation."
	StreamingUnsupported  = "Streaming is not supported by this server."
	PlanNotDrafted        = "I could not produce a session plan that passes this platform's validation (%s). Nothing was saved. Tell me the duration, player count and focus and I will try again."
	PlanNotDraftedGeneric = "I could not produce a session plan that passes this platform's validation. Nothing was saved. Tell me the duration, player count and focus and I will try again."
	AnalysisFailed        = "The assistant could not complete this analysis. Try again."
	ReviewFailed          = "The assistant could not complete this review. Try again."
	ToolFailed            = "This data could not be read right now."
	DraftNotSaved         = "The drafted session could not be saved. %s Nothing was stored; try again."
	MessageLength         = "Write a message of at most 4000 characters."
)
