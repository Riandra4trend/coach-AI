import { useCallback, useSyncExternalStore } from "react";
import {
	THEME,
	THEME_ATTRIBUTE,
	THEME_STORAGE_KEY,
	type TTheme,
} from "../../lib/theme";

export type TThemeState = { dark: boolean; toggle: () => void };

const subscribe = (onChange: () => void): (() => void) => {
	const observer = new MutationObserver(onChange);
	observer.observe(document.documentElement, {
		attributes: true,
		attributeFilter: [THEME_ATTRIBUTE],
	});
	return (): void => observer.disconnect();
};

const currentTheme = (): TTheme =>
	document.documentElement.dataset.theme === THEME.DARK
		? THEME.DARK
		: THEME.LIGHT;

const serverTheme = (): TTheme => THEME.LIGHT;

export const useTheme = (): TThemeState => {
	const theme = useSyncExternalStore(subscribe, currentTheme, serverTheme);
	const toggle = useCallback((): void => {
		const next = theme === THEME.DARK ? THEME.LIGHT : THEME.DARK;
		document.documentElement.dataset.theme = next;
		window.localStorage.setItem(THEME_STORAGE_KEY, next);
	}, [theme]);
	return { dark: theme === THEME.DARK, toggle };
};
