import { ERROR_MESSAGE } from "../messages";
import { EApiError, isClientErrorStatus } from "./api-error";

export type TFieldError = { field: string; message: string };

const isRuntimeFault = (error: unknown): boolean =>
	error instanceof TypeError ||
	error instanceof SyntaxError ||
	error instanceof ReferenceError ||
	error instanceof RangeError;

export const displayMessage = (error: unknown): string =>
	error instanceof Error && !isRuntimeFault(error)
		? error.message
		: ERROR_MESSAGE.UNEXPECTED;

export const errorReference = (error: unknown): string | null =>
	error instanceof EApiError &&
	error.requestId !== undefined &&
	!isClientErrorStatus(error.status)
		? error.requestId
		: null;

export const errorField = (error: unknown): TFieldError | null =>
	error instanceof EApiError && error.field !== undefined
		? { field: error.field, message: error.message }
		: null;
