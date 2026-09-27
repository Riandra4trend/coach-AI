import type { NextRequest } from "next/server";

const hopByHop = new Set([
  "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
  "te", "trailer", "transfer-encoding", "upgrade", "content-encoding", "content-length",
]);

export async function proxy(request: NextRequest): Promise<Response> {
  // The browser only ever talks to this origin; the Go API stays private. The upstream address is
  // read per request so one built image can run in any environment.
  const upstream = (process.env.API_INTERNAL_URL || "http://127.0.0.1:8080").replace(/\/$/, "");
  const target = new URL(request.nextUrl.pathname + request.nextUrl.search, upstream);
  const headers = new Headers();
  for (const [name, value] of request.headers) {
    if (!hopByHop.has(name.toLowerCase()) && name.toLowerCase() !== "host") headers.set(name, value);
  }
  const forwarded = request.headers.get("x-forwarded-for");
  const client = request.headers.get("x-real-ip");
  if (!forwarded && client) headers.set("x-forwarded-for", client);

  const hasBody = request.method !== "GET" && request.method !== "HEAD";
  let response: Response;
  try {
    response = await fetch(target, {
      method: request.method,
      headers,
      body: hasBody ? request.body : undefined,
      // Streaming request bodies (file uploads) require an explicit half-duplex declaration.
      ...(hasBody ? { duplex: "half" } : {}),
      redirect: "manual",
      cache: "no-store",
    } as RequestInit);
  } catch {
    return Response.json(
      { error: "The application server is unreachable. Check that the API is running." },
      { status: 502 },
    );
  }

  const outgoing = new Headers();
  for (const [name, value] of response.headers) {
    if (!hopByHop.has(name.toLowerCase()) && name.toLowerCase() !== "set-cookie") outgoing.set(name, value);
  }
  for (const cookie of response.headers.getSetCookie()) outgoing.append("set-cookie", cookie);
  // Server-sent events must not be buffered by any layer in front of them.
  if (outgoing.get("content-type")?.includes("text/event-stream")) outgoing.set("x-accel-buffering", "no");
  return new Response(response.body, { status: response.status, statusText: response.statusText, headers: outgoing });
}

export const proxyHandlers = {
  GET: proxy, POST: proxy, PATCH: proxy, PUT: proxy, DELETE: proxy, HEAD: proxy, OPTIONS: proxy,
};
