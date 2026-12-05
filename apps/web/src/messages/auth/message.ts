export const AUTH_MESSAGE = {
	GOOGLE_NOT_CONFIGURED:
		"Google sign-in is not set up on this server yet. Ask your platform administrator to enable it.",
	NO_SIGN_IN_METHOD:
		"No sign-in method is enabled yet. Ask your platform administrator to set up Google sign-in.",
} as const;

export const AUTH_ERROR_MESSAGE = {
	NOT_CONFIGURED:
		"Google sign-in is not set up on this server yet. Ask your platform administrator to enable it.",
	UNAVAILABLE: "Google sign-in is temporarily unavailable. Try again shortly.",
	CANCELLED: "Google sign-in was cancelled. Start again when you are ready.",
	PROVIDER_ERROR: "Google could not complete the sign-in. Start again.",
	INCOMPLETE: "The Google response was incomplete. Start sign-in again.",
	EXPIRED: "This sign-in link has expired or was already used. Start again.",
	EXCHANGE_FAILED: "Google rejected the sign-in. Start again.",
	IDENTITY_INVALID:
		"Your Google identity could not be verified. Start sign-in again.",
	SERVER_ERROR:
		"Sign-in could not be completed because of a server problem. Try again shortly.",
	UNKNOWN: "Sign-in did not complete. Start again.",
} as const;
