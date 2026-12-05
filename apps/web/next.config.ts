import { readFileSync } from "node:fs";
import { join } from "node:path";
import type { NextConfig } from "next";

const DEV_VERSION = "dev";
const VERSION_FIELD = "version";
const TEXT_ENCODING = "utf8";
const ROOT_PACKAGE_JSON = join(process.cwd(), "..", "..", "package.json");
const ALL_PATHS = "/:path*";
const ROBOTS_HEADER = "X-Robots-Tag";
const NO_INDEX = "noindex, nofollow";

type THeaderRules = Awaited<ReturnType<NonNullable<NextConfig["headers"]>>>;

const responseHeaders = async (): Promise<THeaderRules> => [
  { source: ALL_PATHS, headers: [{ key: ROBOTS_HEADER, value: NO_INDEX }] },
];

const rootVersion = (): string => {
  try {
    const parsed: unknown = JSON.parse(readFileSync(ROOT_PACKAGE_JSON, TEXT_ENCODING));
    const version: unknown = typeof parsed === "object" && parsed !== null ? Reflect.get(parsed, VERSION_FIELD) : undefined;
    return typeof version === "string" && version !== "" ? version : DEV_VERSION;
  } catch {
    return DEV_VERSION;
  }
};

// API requests are forwarded by the route handlers in src/app/api and src/app/auth, which read
// API_INTERNAL_URL at request time. Rewrites are baked in at build time and cannot do that.
const config: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
  env: { APP_VERSION: process.env.APP_VERSION || rootVersion() },
  headers: responseHeaders,
};
export default config;
