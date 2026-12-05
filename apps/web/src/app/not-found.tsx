import Link from "next/link";
import type { FC, ReactElement } from "react";
import { ROUTE } from "../lib/routes";
import { ERROR_MESSAGE } from "../messages";

const NotFoundPage: FC = (): ReactElement => (
	<section className="card stack">
		<h1>{ERROR_MESSAGE.NOT_FOUND_TITLE}</h1>
		<p className="muted">{ERROR_MESSAGE.NOT_FOUND_BODY}</p>
		<div className="actions">
			<Link className="button" href={ROUTE.HOME}>
				{ERROR_MESSAGE.GO_HOME}
			</Link>
		</div>
	</section>
);

export default NotFoundPage;
