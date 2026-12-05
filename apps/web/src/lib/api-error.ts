import { ERROR_MESSAGE } from "../messages";
import { HTTP_STATUS } from "./http";

export const NETWORK_FAILURE_STATUS = 0;

export const CLIENT_ERROR_CODE = {
	NETWORK: "network_error",
	OFFLINE: "offline",
	INVALID_RESPONSE: "invalid_response",
	STREAM_FAILED: "stream_failed",
} as const;

export type TErrorEnvelope = {
	error: string;
	code?: string;
	request_id?: string;
	field?: string;
};

export type TApiFailure = {
	message: string;
	status: number;
	code?: string;
	requestId?: string;
	field?: string;
};

export type TJsonResult = { valid: true; value: unknown } | { valid: false };

const API_ERROR_NAME = "APIError";
const CLIENT_ERROR_FLOOR = 400;
const SERVER_ERROR_FLOOR = 500;

export class EApiError extends Error {
	readonly status: number;
	readonly code: string | undefined;
	readonly requestId: string | undefined;
	readonly field: string | undefined;

	constructor(failure: TApiFailure) {
		super(failure.message);
		this.name = API_ERROR_NAME;
		this.status = failure.status;
		this.code = failure.code;
		this.requestId = failure.requestId;
		this.field = failure.field;
	}
}

const STATUS_MESSAGE: Readonly<Partial<Record<number, string>>> = {
	[HTTP_STATUS.BAD_REQUEST]: ERROR_MESSAGE.VALIDATION,
	[HTTP_STATUS.UNAUTHORIZED]: ERROR_MESSAGE.UNAUTHORIZED,
	[HTTP_STATUS.FORBIDDEN]: ERROR_MESSAGE.FORBIDDEN,
	[HTTP_STATUS.NOT_FOUND]: ERROR_MESSAGE.NOT_FOUND,
	[HTTP_STATUS.CONFLICT]: ERROR_MESSAGE.CONFLICT,
	[HTTP_STATUS.PAYLOAD_TOO_LARGE]: ERROR_MESSAGE.TOO_LARGE,
	[HTTP_STATUS.UNPROCESSABLE]: ERROR_MESSAGE.VALIDATION,
	[HTTP_STATUS.TOO_MANY_REQUESTS]: ERROR_MESSAGE.RATE_LIMITED,
	[HTTP_STATUS.INTERNAL]: ERROR_MESSAGE.INTERNAL,
	[HTTP_STATUS.BAD_GATEWAY]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.SERVICE_UNAVAILABLE]: ERROR_MESSAGE.SERVICE_UNAVAILABLE,
	[HTTP_STATUS.GATEWAY_TIMEOUT]: ERROR_MESSAGE.TIMEOUT,
	[HTTP_STATUS.EDGE_UNKNOWN]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.EDGE_ORIGIN_DOWN]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.EDGE_CONNECT_TIMEOUT]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.EDGE_ORIGIN_UNREACHABLE]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.EDGE_ORIGIN_TIMEOUT]: ERROR_MESSAGE.TIMEOUT,
	[HTTP_STATUS.EDGE_TLS_HANDSHAKE]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.EDGE_TLS_INVALID]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.EDGE_RAILGUN]: ERROR_MESSAGE.SERVER_UNREACHABLE,
	[HTTP_STATUS.EDGE_ORIGIN_ERROR]: ERROR_MESSAGE.SERVER_UNREACHABLE,
};

export const isServerErrorStatus = (status: number): boolean =>
	status >= SERVER_ERROR_FLOOR;

export const isClientErrorStatus = (status: number): boolean =>
	status >= CLIENT_ERROR_FLOOR && !isServerErrorStatus(status);

export const statusMessage = (status: number): string =>
	STATUS_MESSAGE[status] ??
	(isServerErrorStatus(status)
		? ERROR_MESSAGE.INTERNAL
		: ERROR_MESSAGE.UNEXPECTED);

export const parseJson = (text: string): TJsonResult => {
	try {
		return { valid: true, value: JSON.parse(text) };
	} catch {
		return { valid: false };
	}
};

const isRecord = (value: unknown): value is Record<string, unknown> =>
	typeof value === "object" && value !== null && !Array.isArray(value);

const presentText = (value: unknown): string | undefined =>
	typeof value === "string" && value.trim() !== "" ? value : undefined;

export const parseEnvelope = (text: string): TErrorEnvelope | null => {
	const parsed = parseJson(text);
	if (!parsed.valid || !isRecord(parsed.value)) return null;
	const message = presentText(parsed.value.error);
	if (message === undefined) return null;
	return {
		error: message,
		code: presentText(parsed.value.code),
		request_id: presentText(parsed.value.request_id),
		field: presentText(parsed.value.field),
	};
};

export const failureFromResponse = (
	status: number,
	body: string,
	headerRequestId: string | null,
): TApiFailure => {
	const envelope = parseEnvelope(body);
	const requestId = envelope?.request_id ?? presentText(headerRequestId);
	if (envelope === null) {
		return { message: statusMessage(status), status, requestId };
	}
	return {
		message: envelope.error,
		status,
		code: envelope.code,
		requestId,
		field: envelope.field,
	};
};

export const failureFromNetwork = (): TApiFailure => {
	const offline =
		typeof navigator !== "undefined" && navigator.onLine === false;
	return {
		message: offline ? ERROR_MESSAGE.OFFLINE : ERROR_MESSAGE.SERVER_UNREACHABLE,
		status: NETWORK_FAILURE_STATUS,
		code: offline ? CLIENT_ERROR_CODE.OFFLINE : CLIENT_ERROR_CODE.NETWORK,
	};
};

export const invalidResponse = (
	status: number,
	headerRequestId: string | null,
): EApiError =>
	new EApiError({
		message: ERROR_MESSAGE.INVALID_RESPONSE,
		status,
		code: CLIENT_ERROR_CODE.INVALID_RESPONSE,
		requestId: presentText(headerRequestId),
	});

export const streamFailure = (
	payload: string,
	status: number,
	headerRequestId: string | null,
): EApiError => {
	const envelope = parseEnvelope(payload);
	return new EApiError({
		message: envelope?.error ?? ERROR_MESSAGE.STREAM_FAILED,
		status,
		code: envelope?.code ?? CLIENT_ERROR_CODE.STREAM_FAILED,
		requestId: envelope?.request_id ?? presentText(headerRequestId),
	});
};
