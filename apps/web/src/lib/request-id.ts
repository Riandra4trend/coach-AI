const REQUEST_ID_FORMAT = /^[A-Za-z0-9._:-]{8,128}$/;

export const isRequestId = (value: string): boolean =>
	REQUEST_ID_FORMAT.test(value);

export const requestIdFrom = (inbound: string | null): string =>
	inbound !== null && isRequestId(inbound) ? inbound : crypto.randomUUID();
