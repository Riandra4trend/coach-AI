import { HEALTH_STATUS, type THealthResponse } from "../../lib/health";
import { CACHE_CONTROL, HTTP_HEADER } from "../../lib/http";
import { APP_VERSION } from "../../lib/version";

export const dynamic = "force-dynamic";

export const GET = (): Response => {
	const body: THealthResponse = {
		status: HEALTH_STATUS.OK,
		version: APP_VERSION,
	};
	return Response.json(body, {
		headers: { [HTTP_HEADER.CACHE_CONTROL]: CACHE_CONTROL.NO_STORE },
	});
};
