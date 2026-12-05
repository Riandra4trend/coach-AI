import type { NextRequest } from "next/server";
import { HTTP_HEADER, HTTP_METHOD } from "./http";
import type { TLogFields } from "./log/logger";
import { gatewayErrorResponse, isGatewayFailure, reportGatewayFailure, reportServerError, reportUnreachable, unreachableResponse } from "./proxy-failure";
import { accessCredentials, downstreamHeaders, upstreamHeaders, upstreamOrigin } from "./proxy-headers";
import { requestIdFrom } from "./request-id";

export async function proxy(request: NextRequest): Promise<Response> {
  // The browser only ever talks to this origin; the Go API stays private. The upstream address is
  // read per request so one built image can run in any environment.
  const upstream = upstreamOrigin();
  const target = new URL(request.nextUrl.pathname + request.nextUrl.search, upstream);
  const requestId = requestIdFrom(request.headers.get(HTTP_HEADER.CF_RAY) ?? request.headers.get(HTTP_HEADER.REQUEST_ID));
  const started = Date.now();
  const logFields = (): TLogFields => ({
    request_id: requestId, method: request.method, path: request.nextUrl.pathname, upstream, duration_ms: Date.now() - started,
  });

  const hasBody = request.method !== HTTP_METHOD.GET && request.method !== HTTP_METHOD.HEAD;
  let response: Response;
  try {
    response = await fetch(target, {
      method: request.method,
      headers: upstreamHeaders(request.headers, requestId, accessCredentials()),
      body: hasBody ? request.body : undefined,
      // Streaming request bodies (file uploads) require an explicit half-duplex declaration.
      ...(hasBody ? { duplex: "half" } : {}),
      redirect: "manual",
      cache: "no-store",
    } as RequestInit);
  } catch (failure) {
    reportUnreachable(logFields(), failure);
    return unreachableResponse(requestId);
  }

  if (isGatewayFailure(response, request.method)) {
    reportGatewayFailure(logFields(), response.status);
    void response.body?.cancel().catch((): undefined => undefined);
    return gatewayErrorResponse(response.status, requestId);
  }
  reportServerError(logFields(), response.status);
  return new Response(response.body, { status: response.status, statusText: response.statusText, headers: downstreamHeaders(response.headers, requestId) });
}

export const proxyHandlers = {
  GET: proxy, POST: proxy, PATCH: proxy, PUT: proxy, DELETE: proxy, HEAD: proxy, OPTIONS: proxy,
};
