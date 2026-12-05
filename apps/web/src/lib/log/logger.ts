import { ENV_KEY, ENVIRONMENT, readEnv, runtimeEnvironment } from "../env";
import { APP_VERSION } from "../version";
import type { TLogEvent } from "./events";
import { redactFields, type TRedactedFields } from "./redact";
import { throttle } from "./throttle";

export const LOG_LEVEL = {
	DEBUG: "debug",
	INFO: "info",
	WARN: "warn",
	ERROR: "error",
} as const;

export type TLogLevel = (typeof LOG_LEVEL)[keyof typeof LOG_LEVEL];

export type TLogFields = Record<string, unknown>;

type TLogMethod = (event: TLogEvent, fields?: TLogFields) => void;

export type TLogger = {
	debug: TLogMethod;
	info: TLogMethod;
	warn: TLogMethod;
	error: TLogMethod;
	throttled: (
		level: TLogLevel,
		event: TLogEvent,
		key: string,
		fields: TLogFields,
	) => void;
};

const SERVICE_NAME = "coach-web";
const SUPPRESSED_FIELD = "suppressed";
const UNSERIALIZABLE_FIELD = "unserializable";
const KEY_SEPARATOR = ":";
const FIELD_SEPARATOR = " ";
const VALUE_SEPARATOR = "=";

const LEVEL_RANK: Readonly<Record<TLogLevel, number>> = {
	[LOG_LEVEL.DEBUG]: 10,
	[LOG_LEVEL.INFO]: 20,
	[LOG_LEVEL.WARN]: 30,
	[LOG_LEVEL.ERROR]: 40,
};

const BASE_FIELD = {
	TIME: "time",
	LEVEL: "level",
	EVENT: "event",
	SERVICE: "service",
	VERSION: "version",
	ENV: "env",
} as const;

const BASE_KEYS: ReadonlySet<string> = new Set(Object.values(BASE_FIELD));

const isLogLevel = (value: string | undefined): value is TLogLevel =>
	value !== undefined && Object.hasOwn(LEVEL_RANK, value);

const minimumLevel = (environment: string): TLogLevel => {
	const configured = readEnv(ENV_KEY.LOG_LEVEL)?.toLowerCase();
	if (isLogLevel(configured)) return configured;
	return environment === ENVIRONMENT.PRODUCTION
		? LOG_LEVEL.INFO
		: LOG_LEVEL.DEBUG;
};

const withoutBaseKeys = (fields: TRedactedFields): TRedactedFields =>
	Object.fromEntries(
		Object.entries(fields).filter(([key]): boolean => !BASE_KEYS.has(key)),
	);

const formatValue = (value: unknown): string =>
	typeof value === "string" ? value : String(JSON.stringify(value));

const readableLine = (
	level: TLogLevel,
	event: TLogEvent,
	fields: TRedactedFields,
): string =>
	[
		level.toUpperCase(),
		event,
		...Object.entries(fields).map(
			([key, value]): string => `${key}${VALUE_SEPARATOR}${formatValue(value)}`,
		),
	].join(FIELD_SEPARATOR);

const jsonLine = (base: TRedactedFields, fields: TRedactedFields): string => {
	try {
		return JSON.stringify({ ...base, ...fields });
	} catch {
		return JSON.stringify({ ...base, [UNSERIALIZABLE_FIELD]: true });
	}
};

const emit = (level: TLogLevel, event: TLogEvent, fields: TLogFields): void => {
	const environment = runtimeEnvironment();
	if (LEVEL_RANK[level] < LEVEL_RANK[minimumLevel(environment)]) return;
	const safe = withoutBaseKeys(redactFields(fields));
	const base = {
		[BASE_FIELD.TIME]: new Date().toISOString(),
		[BASE_FIELD.LEVEL]: level,
		[BASE_FIELD.EVENT]: event,
		[BASE_FIELD.SERVICE]: SERVICE_NAME,
		[BASE_FIELD.VERSION]: APP_VERSION,
		[BASE_FIELD.ENV]: environment,
	};
	console.log(
		environment === ENVIRONMENT.DEVELOPMENT
			? readableLine(level, event, safe)
			: jsonLine(base, safe),
	);
};

export const logger: TLogger = {
	debug: (event, fields = {}): void => emit(LOG_LEVEL.DEBUG, event, fields),
	info: (event, fields = {}): void => emit(LOG_LEVEL.INFO, event, fields),
	warn: (event, fields = {}): void => emit(LOG_LEVEL.WARN, event, fields),
	error: (event, fields = {}): void => emit(LOG_LEVEL.ERROR, event, fields),
	throttled: (level, event, key, fields): void => {
		const suppressed = throttle(`${event}${KEY_SEPARATOR}${key}`, Date.now());
		if (suppressed === null) return;
		emit(
			level,
			event,
			suppressed > 0 ? { ...fields, [SUPPRESSED_FIELD]: suppressed } : fields,
		);
	},
};
