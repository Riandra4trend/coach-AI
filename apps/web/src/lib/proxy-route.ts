import { proxy } from "./proxy";

// Node runtime and no caching: the proxy streams chat responses and forwards session cookies.
export const runtime = "nodejs";
export const dynamic = "force-dynamic";

export const GET = proxy;
export const POST = proxy;
export const PATCH = proxy;
export const PUT = proxy;
export const DELETE = proxy;
export const HEAD = proxy;
export const OPTIONS = proxy;
