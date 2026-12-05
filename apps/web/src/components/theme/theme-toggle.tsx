"use client";

import { Moon, Sun } from "lucide-react";
import type { FC, ReactElement } from "react";
import { THEME_MESSAGE } from "../../messages";
import { useTheme } from "./use-theme";

const ICON_SIZE = 18;

export const ThemeToggle: FC = (): ReactElement => {
	const theme = useTheme();
	return (
		<button
			type="button"
			className="icon-button"
			onClick={theme.toggle}
			aria-label={
				theme.dark
					? THEME_MESSAGE.SWITCH_TO_LIGHT
					: THEME_MESSAGE.SWITCH_TO_DARK
			}
		>
			{theme.dark ? <Sun size={ICON_SIZE} /> : <Moon size={ICON_SIZE} />}
		</button>
	);
};
