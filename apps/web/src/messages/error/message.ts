export const ERROR_MESSAGE = {
	OFFLINE: "You are offline. Check your internet connection, then try again.",
	SERVER_UNREACHABLE:
		"The coaching server could not be reached. Try again in a moment.",
	SERVICE_UNAVAILABLE:
		"The service is temporarily unavailable. Try again in a few minutes.",
	TIMEOUT: "The server took too long to respond. Try again in a moment.",
	INTERNAL:
		"Something went wrong on the server. Try again, and contact your administrator if it keeps happening.",
	UNEXPECTED: "The request could not be completed.",
	UNAUTHORIZED: "Your session has ended. Sign in again to continue.",
	FORBIDDEN: "You do not have permission to do this.",
	NOT_FOUND: "This item could not be found. It may have been deleted.",
	CONFLICT:
		"This record changed while you were working on it. Reload it and try again.",
	TOO_LARGE: "The upload is too large.",
	VALIDATION: "Some of the details are not valid. Check them and try again.",
	RATE_LIMITED: "Too many requests. Wait a moment, then try again.",
	INVALID_RESPONSE:
		"The server sent a response the app could not read. Try again.",
	STREAM_MISSING: "The server did not provide a response stream.",
	STREAM_FAILED: "The coach response failed.",
	STREAM_INTERRUPTED:
		"The response was interrupted before completion. Your conversation history can be refreshed.",
	REFERENCE_LABEL: "Reference:",
	TRY_AGAIN: "Try again",
	RETRYING: "Trying again…",
	PAGE_TITLE: "This page could not be displayed",
	PAGE_BODY:
		"Something went wrong while showing this page. Nothing you saved has been lost.",
	APP_TITLE: "The coaching workspace could not be displayed",
	APP_BODY:
		"Something went wrong while starting the workspace. Nothing you saved has been lost.",
	NOT_FOUND_TITLE: "Page not found",
	NOT_FOUND_BODY:
		"This address does not exist in the coaching workspace. The link may be out of date.",
	GO_HOME: "Back to the dashboard",
} as const;
