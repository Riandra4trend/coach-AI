export const CALENDAR_MESSAGE = {
	CONNECTED:
		"Google Calendar connected. Choose the calendar that should receive your events.",
} as const;

export const CALENDAR_ERROR_MESSAGE = {
	NOT_CONFIGURED:
		"Google Calendar is not set up on this server yet. Ask your platform administrator.",
	UNAVAILABLE:
		"Google Calendar is temporarily unavailable. Try connecting again shortly.",
	CANCELLED:
		"The Google Calendar connection was cancelled. Connect again when you are ready.",
	PROVIDER_ERROR: "Google could not complete the connection. Start again.",
	INCOMPLETE: "The Google response was incomplete. Start the connection again.",
	EXPIRED: "This connection link has expired or was already used. Start again.",
	WRONG_ACCOUNT:
		"Sign in as the coach who started the connection, then try again.",
	EXCHANGE_FAILED: "Google rejected the authorization. Start again.",
	NO_REFRESH_TOKEN:
		"Google did not grant ongoing access. Remove this app's access in your Google account, then connect again.",
	SERVER_ERROR: "The Google connection could not be saved. Try again shortly.",
	UNKNOWN: "The Google Calendar connection did not complete. Start again.",
} as const;
