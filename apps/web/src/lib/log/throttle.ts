const THROTTLE_WINDOW_MS = 10_000;

type TThrottleState = { last: number; suppressed: number };

const states = new Map<string, TThrottleState>();

export const throttle = (key: string, now: number): number | null => {
	const state = states.get(key);
	if (state !== undefined && now - state.last < THROTTLE_WINDOW_MS) {
		state.suppressed += 1;
		return null;
	}
	states.set(key, { last: now, suppressed: 0 });
	return state?.suppressed ?? 0;
};
