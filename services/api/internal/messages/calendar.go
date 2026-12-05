package messages

const (
	CalendarNotConfigured      = "Google Calendar is not configured on this server. Ask your administrator to finish the setup."
	CalendarTokenUnreadable    = "The stored Google authorization could not be read. Reconnect Google Calendar."
	CalendarTokenUndecryptable = "The stored Google authorization could not be decrypted. Reconnect Google Calendar."
	CalendarReconnect          = "Google refused the stored authorization. Reconnect Google Calendar."
	CalendarExportRejected     = "Google Calendar rejected the last export. Reconnect or retry."
	CalendarRemoveFailed       = "A cancelled event could not be removed from Google Calendar."
	CalendarUnreachable        = "Google Calendar could not be reached. Try again shortly."
	CalendarConnectFirst       = "Connect Google Calendar first."
	CalendarTeamForbidden      = "This team is not accessible."
	CalendarSyncWorkerDown     = "The background worker is not running, so synchronization cannot be queued."
)
