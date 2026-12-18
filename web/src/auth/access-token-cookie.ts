const ACCESS_TOKEN_COOKIE = "accessToken";

// The backend still expects a Bearer header, so this cookie must be readable by JS.
const cookieAttributes = () => `Path=/; SameSite=Lax${location.protocol === "https:" ? "; Secure" : ""}`;

export const readAccessToken = (): string | undefined => {
	const entry = document.cookie.split(";").find((part) => part.trim().startsWith(`${ACCESS_TOKEN_COOKIE}=`));
	if (!entry) return undefined;
	try {
		return decodeURIComponent(entry.trim().slice(ACCESS_TOKEN_COOKIE.length + 1)) || undefined;
	} catch {
		return undefined;
	}
};

export const writeAccessToken = (token: string): void => {
	// Keep this a session cookie; long-lived login is controlled by the backend refresh cookie.
	// biome-ignore lint/suspicious/noDocumentCookie: Routing and request dispatch need synchronous cookie access, including on HTTP.
	document.cookie = `${ACCESS_TOKEN_COOKIE}=${encodeURIComponent(token)}; ${cookieAttributes()}`;
};

export const clearAccessToken = (): void => {
	// biome-ignore lint/suspicious/noDocumentCookie: Clear synchronously before another request can reuse the credential.
	document.cookie = `${ACCESS_TOKEN_COOKIE}=; Max-Age=0; ${cookieAttributes()}`;
};
