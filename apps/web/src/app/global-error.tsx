"use client";

import "./globals.css";
import type { FC, ReactElement } from "react";
import { ErrorReference } from "../components/error-reference";
import type { TErrorPageProps } from "../lib/error-page";
import { ERROR_MESSAGE } from "../messages";

const DOCUMENT_LANGUAGE = "en";

const GlobalError: FC<TErrorPageProps> = (props): ReactElement => (
	<html lang={DOCUMENT_LANGUAGE}>
		<body>
			<title>{ERROR_MESSAGE.APP_TITLE}</title>
			<main className="signin">
				<div className="card" role="alert">
					<h1>{ERROR_MESSAGE.APP_TITLE}</h1>
					<p className="muted">{ERROR_MESSAGE.APP_BODY}</p>
					<ErrorReference reference={props.error.digest} />
					<button className="button" type="button" onClick={props.retry}>
						{ERROR_MESSAGE.TRY_AGAIN}
					</button>
				</div>
			</main>
		</body>
	</html>
);

export default GlobalError;
