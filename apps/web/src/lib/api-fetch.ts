import { EApiError, failureFromNetwork } from "./api-error";

const ABORT_ERROR_NAME = "AbortError";

export const isAbort = (
	failure: unknown,
	signal?: AbortSignal | null,
): boolean =>
	signal?.aborted === true ||
	(failure instanceof Error && failure.name === ABORT_ERROR_NAME);

export const fetchOrFail = async (
	input: string,
	init: RequestInit,
): Promise<Response> => {
	try {
		return await fetch(input, init);
	} catch (failure) {
		if (isAbort(failure, init.signal)) throw failure;
		throw new EApiError(failureFromNetwork());
	}
};
