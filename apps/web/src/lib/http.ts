export const HTTP_STATUS = {
	NO_CONTENT: 204,
	BAD_REQUEST: 400,
	UNAUTHORIZED: 401,
	FORBIDDEN: 403,
	NOT_FOUND: 404,
	CONFLICT: 409,
	PAYLOAD_TOO_LARGE: 413,
	UNPROCESSABLE: 422,
	TOO_MANY_REQUESTS: 429,
	INTERNAL: 500,
	BAD_GATEWAY: 502,
	SERVICE_UNAVAILABLE: 503,
	GATEWAY_TIMEOUT: 504,
	EDGE_UNKNOWN: 520,
	EDGE_ORIGIN_DOWN: 521,
	EDGE_CONNECT_TIMEOUT: 522,
	EDGE_ORIGIN_UNREACHABLE: 523,
	EDGE_ORIGIN_TIMEOUT: 524,
	EDGE_TLS_HANDSHAKE: 525,
	EDGE_TLS_INVALID: 526,
	EDGE_RAILGUN: 527,
	EDGE_ORIGIN_ERROR: 530,
} as const;

export const HTTP_HEADER = {
	CACHE_CONTROL: "cache-control",
	CONTENT_TYPE: "content-type",
	REQUEST_ID: "x-request-id",
	REAL_IP: "x-real-ip",
	FORWARDED_FOR: "x-forwarded-for",
	TRUE_CLIENT_IP: "true-client-ip",
	CF_CONNECTING_IP: "cf-connecting-ip",
	CF_RAY: "cf-ray",
	CDN_LOOP: "cdn-loop",
	ACCESS_CLIENT_ID: "cf-access-client-id",
	ACCESS_CLIENT_SECRET: "cf-access-client-secret",
	ACCEL_BUFFERING: "x-accel-buffering",
	SET_COOKIE: "set-cookie",
	HOST: "host",
} as const;

export const CACHE_CONTROL = { NO_STORE: "no-store" } as const;

export const CONTENT_TYPE_MARKER = {
	JSON: "json",
	EVENT_STREAM: "text/event-stream",
} as const;

export const HTTP_METHOD = {
	GET: "GET",
	HEAD: "HEAD",
	POST: "POST",
	PUT: "PUT",
	PATCH: "PATCH",
	DELETE: "DELETE",
	OPTIONS: "OPTIONS",
} as const;
