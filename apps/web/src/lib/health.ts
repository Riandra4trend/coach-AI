export const HEALTH_STATUS = { OK: "ok" } as const;

export type THealthStatus = (typeof HEALTH_STATUS)[keyof typeof HEALTH_STATUS];

export type THealthResponse = { status: THealthStatus; version: string };
