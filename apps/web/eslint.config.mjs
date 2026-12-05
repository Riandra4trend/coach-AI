import { defineConfig, globalIgnores } from "eslint/config";
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTypescript from "eslint-config-next/typescript";

export default defineConfig([
  ...nextVitals,
  ...nextTypescript,
  // eslint-plugin-react's automatic React version detection crashes under ESLint 10, so the
  // version is stated explicitly.
  { settings: { react: { version: "19.3.0" } } },
  globalIgnores([".next/**", ".open-next/**", ".wrangler/**", "playwright-report/**", "test-results/**", "src/lib/openapi.d.ts", "next-env.d.ts"]),
]);
