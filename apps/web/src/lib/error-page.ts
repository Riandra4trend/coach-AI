export type TDigestError = Error & { digest?: string };

export type TErrorPageProps = { error: TDigestError; retry: () => void };
