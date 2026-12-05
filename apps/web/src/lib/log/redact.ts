export const REDACTED = "[redacted]";

const EMAIL_PLACEHOLDER = "[email]";
const PHONE_PLACEHOLDER = "[phone]";
const URL_CREDENTIALS_REPLACEMENT = "$1***@";
const QUERY_SECRET_REPLACEMENT = `$1${REDACTED}`;
const TRUNCATED = "[truncated]";
const MAX_DEPTH = 6;
const MAX_STACK_LENGTH = 2000;

const ERROR_PROPERTY = { CODE: "code", DIGEST: "digest" } as const;

type TErrorProperty = (typeof ERROR_PROPERTY)[keyof typeof ERROR_PROPERTY];

const SENSITIVE_KEY =
	/authorization|cookie|password|passwd|secret|token|api[-_]?key|access[-_]?key|private[-_]?key|credential|signature/i;
const URL_CREDENTIALS = /\b([a-z][a-z0-9+.-]*:\/\/)[^\s/?#@]+@/gi;
const QUERY_SECRET =
	/([?&][^=&\s#]*(?:token|secret|password|key|code|state|signature|credential)[^=&\s#]*=)[^&\s#]+/gi;
const EMAIL =
	/[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}/g;
const PHONE =
	/(?<![\w-])(?:\+\d{1,3}[\s-]?|0)\d{2,4}(?:[\s-]?\d{2,4}){2,3}(?![\w-])/g;

export type TRedactedFields = Record<string, unknown>;

const isRecord = (value: unknown): value is Record<string, unknown> =>
	typeof value === "object" && value !== null && !Array.isArray(value);

export const scrub = (text: string): string =>
	text
		.replace(URL_CREDENTIALS, URL_CREDENTIALS_REPLACEMENT)
		.replace(QUERY_SECRET, QUERY_SECRET_REPLACEMENT)
		.replace(EMAIL, EMAIL_PLACEHOLDER)
		.replace(PHONE, PHONE_PLACEHOLDER);

const textProperty = (
	error: Error,
	key: TErrorProperty,
): string | undefined => {
	const value: unknown = Reflect.get(error, key);
	return typeof value === "string" ? value : undefined;
};

const serializeError = (error: Error, depth: number): TRedactedFields => {
	const code = textProperty(error, ERROR_PROPERTY.CODE);
	const digest = textProperty(error, ERROR_PROPERTY.DIGEST);
	return {
		name: error.name,
		message: scrub(error.message),
		...(code === undefined ? {} : { code }),
		...(digest === undefined ? {} : { digest }),
		...(error.stack === undefined
			? {}
			: { stack: scrub(error.stack.slice(0, MAX_STACK_LENGTH)) }),
		...(error.cause === undefined
			? {}
			: { cause: redactValue(error.cause, depth + 1) }),
	};
};

const redactRecord = (
	record: Record<string, unknown>,
	depth: number,
): TRedactedFields =>
	Object.fromEntries(
		Object.entries(record).map(([key, item]): [string, unknown] => [
			key,
			SENSITIVE_KEY.test(key) ? REDACTED : redactValue(item, depth + 1),
		]),
	);

export const redactValue = (value: unknown, depth: number): unknown => {
	if (depth > MAX_DEPTH) return TRUNCATED;
	if (typeof value === "string") return scrub(value);
	if (value instanceof Error) return serializeError(value, depth);
	if (Array.isArray(value)) {
		return value.map((item): unknown => redactValue(item, depth + 1));
	}
	if (isRecord(value)) return redactRecord(value, depth);
	return value;
};

export const redactFields = (
	fields: Record<string, unknown>,
): TRedactedFields => redactRecord(fields, 0);
