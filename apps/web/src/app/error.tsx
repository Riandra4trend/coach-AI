"use client";

import Link from "next/link";
import type { FC, ReactElement } from "react";
import { ErrorReference } from "../components/error-reference";
import type { TErrorPageProps } from "../lib/error-page";
import { ROUTE } from "../lib/routes";
import { ERROR_MESSAGE } from "../messages";

const ErrorPage: FC<TErrorPageProps> = (props): ReactElement => (
	<section className="card stack" role="alert">
		<h1>{ERROR_MESSAGE.PAGE_TITLE}</h1>
		<p className="muted">{ERROR_MESSAGE.PAGE_BODY}</p>
		<ErrorReference reference={props.error.digest} />
		<div className="actions">
			<button className="button" type="button" onClick={props.retry}>
				{ERROR_MESSAGE.TRY_AGAIN}
			</button>
			<Link className="button secondary" href={ROUTE.HOME}>
				{ERROR_MESSAGE.GO_HOME}
			</Link>
		</div>
	</section>
);

export default ErrorPage;
