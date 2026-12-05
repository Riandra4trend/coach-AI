import type { FC, ReactElement } from "react";
import { ERROR_MESSAGE, SESSION_MESSAGE } from "../messages";
import { ErrorNotice } from "./ui";

type TWorkspaceErrorProps = {
	error: unknown;
	retrying: boolean;
	onRetry: () => void;
};

export const WorkspaceError: FC<TWorkspaceErrorProps> = (
	props,
): ReactElement => (
	<main className="signin">
		<div className="card">
			<h1>{SESSION_MESSAGE.LOAD_FAILED_TITLE}</h1>
			<ErrorNotice error={props.error} />
			<button
				className="button"
				type="button"
				onClick={props.onRetry}
				disabled={props.retrying}
			>
				{props.retrying ? ERROR_MESSAGE.RETRYING : ERROR_MESSAGE.TRY_AGAIN}
			</button>
		</div>
	</main>
);
