import { ERROR_MESSAGE } from "../messages";
import {
	isClientErrorStatus,
	isServerErrorStatus,
	statusMessage,
	type TErrorEnvelope,
} from "./api-error";
import {
	CACHE_CONTROL,
	CONTENT_TYPE_MARKER,
	HTTP_HEADER,
	HTTP_METHOD,
	HTTP_STATUS,
} from "./http";
import { LOG_EVENT } from "./log/events";
import { LOG_LEVEL, logger, type TLogFields } from "./log/logger";

export const UPSTREAM_ERROR_CODE = {
	UNREACHABLE: "upstream_unreachable",
	GATEWAY: "upstream_gateway_error",
} as const;

const envelopeResponse = (
	status: number,
	envelope: TErrorEnvelope,
	requestId: string,
): Response =>
	Response.json(envelope, {
		status,
		headers: {
			[HTTP_HEADER.REQUEST_ID]: requestId,
			[HTTP_HEADER.CACHE_CONTROL]: CACHE_CONTROL.NO_STORE,
		},
	});

export const unreachableResponse = (requestId: string): Response =>
	envelopeResponse(
		HTTP_STATUS.BAD_GATEWAY,
		{
			error: ERROR_MESSAGE.SERVER_UNREACHABLE,
			code: UPSTREAM_ERROR_CODE.UNREACHABLE,
			request_id: requestId,
		},
		requestId,
	);

export const gatewayErrorResponse = (
	status: number,
	requestId: string,
): Response =>
	envelopeResponse(
		status,
		{
			error: statusMessage(status),
			code: UPSTREAM_ERROR_CODE.GATEWAY,
			request_id: requestId,
		},
		requestId,
	);

const isJson = (response: Response): boolean =>
	(response.headers.get(HTTP_HEADER.CONTENT_TYPE) ?? "").includes(
		CONTENT_TYPE_MARKER.JSON,
	);

export const isGatewayFailure = (response: Response, method: string): boolean =>
	(isClientErrorStatus(response.status) ||
		isServerErrorStatus(response.status)) &&
	method !== HTTP_METHOD.HEAD &&
	!isJson(response);

export const reportUnreachable = (fields: TLogFields, failure: unknown): void =>
	logger.throttled(
		LOG_LEVEL.ERROR,
		LOG_EVENT.UPSTREAM_UNREACHABLE,
		LOG_EVENT.UPSTREAM_UNREACHABLE,
		{ ...fields, error: failure },
	);

export const reportGatewayFailure = (
	fields: TLogFields,
	status: number,
): void =>
	logger.throttled(
		isServerErrorStatus(status) ? LOG_LEVEL.ERROR : LOG_LEVEL.WARN,
		LOG_EVENT.UPSTREAM_GATEWAY_ERROR,
		String(status),
		{ ...fields, status },
	);

export const reportServerError = (fields: TLogFields, status: number): void => {
	if (isServerErrorStatus(status)) {
		logger.debug(LOG_EVENT.UPSTREAM_SERVER_ERROR, { ...fields, status });
	}
};
