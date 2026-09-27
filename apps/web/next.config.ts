import type { NextConfig } from "next";

// API requests are forwarded by the route handlers in src/app/api and src/app/auth, which read
// API_INTERNAL_URL at request time. Rewrites are baked in at build time and cannot do that.
const config: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
};
export default config;
