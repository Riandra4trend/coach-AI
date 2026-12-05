import { ENV_KEY, readEnv } from "./env";
import { CONTENT_TYPE_MARKER, HTTP_HEADER } from "./http";

export type TAccessCredentials = { clientId: string; clientSecret: string };

const DEFAULT_UPSTREAM = "http://127.0.0.1:8080";
const TRAILING_SLASH = /\/$/;
const CLOUDFLARE_PREFIX = "cf-";
const ACCEL_BUFFERING_OFF = "no";

const HOP_BY_HOP: ReadonlySet<string> = new Set([
	"connection",
	"keep-alive",
	"proxy-authenticate",
	"proxy-authorization",
	"te",
	"trailer",
	"transfer-encoding",
	"upgrade",
	"content-encoding",
	"content-length",
]);

const NEVER_FORWARDED: ReadonlySet<string> = new Set([
	HTTP_HEADER.HOST,
	HTTP_HEADER.CDN_LOOP,
	HTTP_HEADER.TRUE_CLIENT_IP,
	HTTP_HEADER.REQUEST_ID,
]);

export const upstreamOrigin = (): string =>
	(readEnv(ENV_KEY.API_INTERNAL_URL) ?? DEFAULT_UPSTREAM).replace(
		TRAILING_SLASH,
		"",
	);

export const accessCredentials = (): TAccessCredentials | null => {
	const clientId = readEnv(ENV_KEY.ACCESS_CLIENT_ID);
	const clientSecret = readEnv(ENV_KEY.ACCESS_CLIENT_SECRET);
	return clientId === undefined || clientSecret === undefined
		? null
		: { clientId, clientSecret };
};

const forwardable = (name: string): boolean => {
	const lower = name.toLowerCase();
	return (
		!HOP_BY_HOP.has(lower) &&
		!NEVER_FORWARDED.has(lower) &&
		!lower.startsWith(CLOUDFLARE_PREFIX)
	);
};

export const upstreamHeaders = (
	incoming: Headers,
	requestId: string,
	access: TAccessCredentials | null,
): Headers => {
	const headers = new Headers();
	for (const [name, value] of incoming) {
		if (forwardable(name)) headers.set(name, value);
	}
	const connectingIp = incoming.get(HTTP_HEADER.CF_CONNECTING_IP);
	if (connectingIp !== null) headers.set(HTTP_HEADER.REAL_IP, connectingIp);
	const client = headers.get(HTTP_HEADER.REAL_IP);
	if (!headers.has(HTTP_HEADER.FORWARDED_FOR) && client !== null) {
		headers.set(HTTP_HEADER.FORWARDED_FOR, client);
	}
	headers.set(HTTP_HEADER.REQUEST_ID, requestId);
	if (access !== null) {
		headers.set(HTTP_HEADER.ACCESS_CLIENT_ID, access.clientId);
		headers.set(HTTP_HEADER.ACCESS_CLIENT_SECRET, access.clientSecret);
	}
	return headers;
};

export const downstreamHeaders = (
	upstream: Headers,
	requestId: string,
): Headers => {
	const headers = new Headers();
	for (const [name, value] of upstream) {
		const lower = name.toLowerCase();
		if (!HOP_BY_HOP.has(lower) && lower !== HTTP_HEADER.SET_COOKIE) {
			headers.set(name, value);
		}
	}
	for (const cookie of upstream.getSetCookie()) {
		headers.append(HTTP_HEADER.SET_COOKIE, cookie);
	}
	const contentType = headers.get(HTTP_HEADER.CONTENT_TYPE) ?? "";
	if (contentType.includes(CONTENT_TYPE_MARKER.EVENT_STREAM)) {
		headers.set(HTTP_HEADER.ACCEL_BUFFERING, ACCEL_BUFFERING_OFF);
	}
	if (!headers.has(HTTP_HEADER.REQUEST_ID)) {
		headers.set(HTTP_HEADER.REQUEST_ID, requestId);
	}
	return headers;
};
