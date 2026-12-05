import type { FC, ReactElement } from "react";
import { ERROR_MESSAGE } from "../messages";

type TErrorReferenceProps = { reference: string | null | undefined };

const REFERENCE_SPACING = { marginTop: 6 } as const;

export const ErrorReference: FC<TErrorReferenceProps> = (
	props,
): ReactElement | null =>
	props.reference ? (
		<p className="muted small" style={REFERENCE_SPACING}>
			{ERROR_MESSAGE.REFERENCE_LABEL} <code>{props.reference}</code>
		</p>
	) : null;
