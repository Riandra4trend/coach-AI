import type { Instrumentation } from "next";
import { HTTP_HEADER } from "./lib/http";
import { LOG_EVENT } from "./lib/log/events";
import { LOG_LEVEL, logger } from "./lib/log/logger";

const QUERY_START = "?";
const DIGEST_PROPERTY = "digest";

const pathOnly = (path: string): string => path.split(QUERY_START, 1)[0];

const firstValue = (
	value: string | string[] | undefined,
): string | undefined => (Array.isArray(value) ? value[0] : value);

const digestOf = (error: unknown): string | undefined => {
	if (typeof error !== "object" || error === null) return undefined;
	const digest: unknown = Reflect.get(error, DIGEST_PROPERTY);
	return typeof digest === "string" ? digest : undefined;
};

export const onRequestError: Instrumentation.onRequestError = (
	error,
	request,
	context,
): void => {
	const digest = digestOf(error);
	logger.throttled(
		LOG_LEVEL.ERROR,
		LOG_EVENT.REQUEST_ERROR,
		digest ?? context.routePath,
		{
			request_id: firstValue(request.headers[HTTP_HEADER.REQUEST_ID]),
			method: request.method,
			path: pathOnly(request.path),
			route: context.routePath,
			route_type: context.routeType,
			digest,
			error,
		},
	);
};
