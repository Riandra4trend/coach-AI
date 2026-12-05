import { AUTH_ERROR_MESSAGE, CALENDAR_ERROR_MESSAGE } from "../messages";
import { EApiError } from "./api-error";
import { HTTP_STATUS } from "./http";
import { isRequestId } from "./request-id";

export const REDIRECT_PARAM = {
	AUTH_ERROR: "auth_error",
	CALENDAR_ERROR: "calendar_error",
	CALENDAR_CONNECTED: "calendar_connected",
	REQUEST_ID: "request_id",
} as const;

export const REDIRECT_ERROR_CODE = {
	NOT_CONFIGURED: "not_configured",
	UNAVAILABLE: "unavailable",
	CANCELLED: "cancelled",
	PROVIDER_ERROR: "provider_error",
	INCOMPLETE: "incomplete",
	EXPIRED: "expired",
	WRONG_ACCOUNT: "wrong_account",
	EXCHANGE_FAILED: "exchange_failed",
	NO_REFRESH_TOKEN: "no_refresh_token",
	IDENTITY_INVALID: "identity_invalid",
	SERVER_ERROR: "server_error",
} as const;

export type TRedirectErrorCode =
	(typeof REDIRECT_ERROR_CODE)[keyof typeof REDIRECT_ERROR_CODE];

export type TQueryReader = Pick<URLSearchParams, "get">;

type TRedirectErrorParam =
	| typeof REDIRECT_PARAM.AUTH_ERROR
	| typeof REDIRECT_PARAM.CALENDAR_ERROR;

type TRedirectMessages = Readonly<Partial<Record<TRedirectErrorCode, string>>>;

type TRedirectCatalogue = { messages: TRedirectMessages; unknown: string };

const REDIRECT_STATUS: Readonly<Partial<Record<TRedirectErrorCode, number>>> = {
	[REDIRECT_ERROR_CODE.SERVER_ERROR]: HTTP_STATUS.INTERNAL,
	[REDIRECT_ERROR_CODE.UNAVAILABLE]: HTTP_STATUS.SERVICE_UNAVAILABLE,
};

const AUTH_CATALOGUE: TRedirectCatalogue = {
	unknown: AUTH_ERROR_MESSAGE.UNKNOWN,
	messages: {
		[REDIRECT_ERROR_CODE.NOT_CONFIGURED]: AUTH_ERROR_MESSAGE.NOT_CONFIGURED,
		[REDIRECT_ERROR_CODE.UNAVAILABLE]: AUTH_ERROR_MESSAGE.UNAVAILABLE,
		[REDIRECT_ERROR_CODE.CANCELLED]: AUTH_ERROR_MESSAGE.CANCELLED,
		[REDIRECT_ERROR_CODE.PROVIDER_ERROR]: AUTH_ERROR_MESSAGE.PROVIDER_ERROR,
		[REDIRECT_ERROR_CODE.INCOMPLETE]: AUTH_ERROR_MESSAGE.INCOMPLETE,
		[REDIRECT_ERROR_CODE.EXPIRED]: AUTH_ERROR_MESSAGE.EXPIRED,
		[REDIRECT_ERROR_CODE.EXCHANGE_FAILED]: AUTH_ERROR_MESSAGE.EXCHANGE_FAILED,
		[REDIRECT_ERROR_CODE.IDENTITY_INVALID]: AUTH_ERROR_MESSAGE.IDENTITY_INVALID,
		[REDIRECT_ERROR_CODE.SERVER_ERROR]: AUTH_ERROR_MESSAGE.SERVER_ERROR,
	},
};

const CALENDAR_CATALOGUE: TRedirectCatalogue = {
	unknown: CALENDAR_ERROR_MESSAGE.UNKNOWN,
	messages: {
		[REDIRECT_ERROR_CODE.NOT_CONFIGURED]: CALENDAR_ERROR_MESSAGE.NOT_CONFIGURED,
		[REDIRECT_ERROR_CODE.UNAVAILABLE]: CALENDAR_ERROR_MESSAGE.UNAVAILABLE,
		[REDIRECT_ERROR_CODE.CANCELLED]: CALENDAR_ERROR_MESSAGE.CANCELLED,
		[REDIRECT_ERROR_CODE.PROVIDER_ERROR]: CALENDAR_ERROR_MESSAGE.PROVIDER_ERROR,
		[REDIRECT_ERROR_CODE.INCOMPLETE]: CALENDAR_ERROR_MESSAGE.INCOMPLETE,
		[REDIRECT_ERROR_CODE.EXPIRED]: CALENDAR_ERROR_MESSAGE.EXPIRED,
		[REDIRECT_ERROR_CODE.WRONG_ACCOUNT]: CALENDAR_ERROR_MESSAGE.WRONG_ACCOUNT,
		[REDIRECT_ERROR_CODE.EXCHANGE_FAILED]:
			CALENDAR_ERROR_MESSAGE.EXCHANGE_FAILED,
		[REDIRECT_ERROR_CODE.NO_REFRESH_TOKEN]:
			CALENDAR_ERROR_MESSAGE.NO_REFRESH_TOKEN,
		[REDIRECT_ERROR_CODE.SERVER_ERROR]: CALENDAR_ERROR_MESSAGE.SERVER_ERROR,
	},
};

const isKnownCode = (
	catalogue: TRedirectCatalogue,
	code: string,
): code is TRedirectErrorCode => Object.hasOwn(catalogue.messages, code);

const referenceFrom = (query: TQueryReader): string | undefined => {
	const reference = query.get(REDIRECT_PARAM.REQUEST_ID);
	return reference !== null && isRequestId(reference) ? reference : undefined;
};

const redirectError = (
	catalogue: TRedirectCatalogue,
	query: TQueryReader,
	param: TRedirectErrorParam,
): EApiError | null => {
	const code = query.get(param);
	if (code === null || code === "") return null;
	const known = isKnownCode(catalogue, code);
	return new EApiError({
		message: known
			? (catalogue.messages[code] ?? catalogue.unknown)
			: catalogue.unknown,
		status: known
			? (REDIRECT_STATUS[code] ?? HTTP_STATUS.BAD_REQUEST)
			: HTTP_STATUS.BAD_REQUEST,
		code: known ? code : undefined,
		requestId: referenceFrom(query),
	});
};

export const authRedirectError = (query: TQueryReader): EApiError | null =>
	redirectError(AUTH_CATALOGUE, query, REDIRECT_PARAM.AUTH_ERROR);

export const calendarRedirectError = (query: TQueryReader): EApiError | null =>
	redirectError(CALENDAR_CATALOGUE, query, REDIRECT_PARAM.CALENDAR_ERROR);
