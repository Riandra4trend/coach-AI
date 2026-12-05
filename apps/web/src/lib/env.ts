export const ENV_KEY = {
	API_INTERNAL_URL: "API_INTERNAL_URL",
	ACCESS_CLIENT_ID: "CF_ACCESS_CLIENT_ID",
	ACCESS_CLIENT_SECRET: "CF_ACCESS_CLIENT_SECRET",
	APP_ENV: "APP_ENV",
	NODE_ENV: "NODE_ENV",
	LOG_LEVEL: "LOG_LEVEL",
} as const;

export type TEnvKey = (typeof ENV_KEY)[keyof typeof ENV_KEY];

export const ENVIRONMENT = {
	PRODUCTION: "production",
	DEVELOPMENT: "development",
} as const;

export const readEnv = (key: TEnvKey): string | undefined => {
	const value = process.env[key]?.trim();
	return value === undefined || value === "" ? undefined : value;
};

export const runtimeEnvironment = (): string =>
	readEnv(ENV_KEY.APP_ENV) ??
	readEnv(ENV_KEY.NODE_ENV) ??
	ENVIRONMENT.DEVELOPMENT;
