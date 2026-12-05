package messages

const (
	Internal             = "The request could not be completed. Please try again."
	Timeout              = "The request took too long to complete. Try again, or narrow the request."
	Unavailable          = "The service is temporarily unavailable. Try again shortly."
	Canceled             = "The request was cancelled before it completed."
	NotFound             = "The requested record was not found."
	RouteNotFound        = "This address does not exist."
	MethodNotAllowed     = "This action is not supported at this address."
	ClientRateLimited    = "Too many requests from this client. Wait a moment and retry."
	Duplicate            = "That record already exists."
	ReferenceUnavailable = "A referenced record is unavailable in this organization."
	ValueOutOfRange      = "One or more values are outside the permitted range."
	Overlap              = "That conflicts with an existing record."
	ChangedWhileSaving   = "The record changed while it was being saved. Try again."
	CalendarOverlap      = "The team or facility already has an overlapping event."
	CalendarDuplicate    = "This training is already scheduled or the resource already exists."
	CurriculumOverlap    = "These dates overlap another active curriculum for this team. Complete or archive it first."
)

const (
	BodyEmpty          = "The request body is empty. Send a JSON object."
	BodyNotJSON        = "The request body is not valid JSON."
	BodyIncomplete     = "The request body ended before the JSON was complete."
	BodyWrongShape     = "The request body must be a JSON object."
	BodyMultipleValues = "Send a single JSON value in the request body."
	BodyTooLarge       = "The request body is too large."
	BodyUnreadable     = "The request body could not be read."
	FieldUnknown       = "The request has an unknown field %q."
	FieldWrongType     = "The field %q must be %s."
	TypeText           = "text"
	TypeNumber         = "a number"
	TypeBoolean        = "true or false"
	TypeList           = "a list"
	TypeObject         = "an object"
	TypeOther          = "a different kind of value"
)
