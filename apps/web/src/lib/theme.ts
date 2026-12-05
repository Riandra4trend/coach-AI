export const THEME = { LIGHT: "light", DARK: "dark" } as const;

export type TTheme = (typeof THEME)[keyof typeof THEME];

export const THEME_STORAGE_KEY = "coach.theme";

export const THEME_ATTRIBUTE = "data-theme";
