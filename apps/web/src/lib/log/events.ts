export const LOG_EVENT = {
	UPSTREAM_UNREACHABLE: "proxy.upstream_unreachable",
	UPSTREAM_GATEWAY_ERROR: "proxy.upstream_gateway_error",
	UPSTREAM_SERVER_ERROR: "proxy.upstream_server_error",
	REQUEST_ERROR: "next.request_error",
} as const;

export type TLogEvent = (typeof LOG_EVENT)[keyof typeof LOG_EVENT];
