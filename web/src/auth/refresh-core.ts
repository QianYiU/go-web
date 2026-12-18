import type { Result } from "#/api";
import type { TokenResponse } from "#/contracts/account";
import { clearAccessToken, readAccessToken, writeAccessToken } from "./access-token-cookie";

type RefreshLockManager = {
	request<T>(name: string, options: { signal: AbortSignal }, callback: () => Promise<T>): Promise<T>;
};

type LockNavigator = Navigator & {
	locks?: RefreshLockManager;
};

type SharedRefreshResult =
	| { type: "refresh-complete"; completedAt: number }
	| { type: "refresh-failed"; completedAt: number };

export type AuthSessionMessage = SharedRefreshResult | { type: "logout" };

type AuthSessionListener = (message: AuthSessionMessage) => void;

const AUTH_REFRESH_LOCK = "auth-refresh";
const AUTH_CHANNEL = "auth-session";
const REFRESH_REQUEST_TIMEOUT_MS = 10_000;
const REFRESH_LOCK_TIMEOUT_MS = REFRESH_REQUEST_TIMEOUT_MS + 2_000;
// Keep this critical-path module independent from the main application config graph.
const API_BASE_URL = import.meta.env.VITE_API_PREFIX_URL || "/api";

const sessionChannel = typeof BroadcastChannel === "undefined" ? null : new BroadcastChannel(AUTH_CHANNEL);
const sessionListeners = new Set<AuthSessionListener>();
let activeRefreshPromise: Promise<void> | null = null;
let earlyRefreshPromise: Promise<void> | null = null;
let earlyRefreshState: "idle" | "started" | "consumed" = "idle";
let lastSharedRefreshResult: SharedRefreshResult | null = null;

const failedRefreshResult = (): SharedRefreshResult => ({
	type: "refresh-failed",
	completedAt: Date.now(),
});

const notifySessionListeners = (message: AuthSessionMessage) => {
	for (const listener of sessionListeners) {
		listener(message);
	}
};

sessionChannel?.addEventListener("message", (event: MessageEvent<AuthSessionMessage>) => {
	const message = event.data;
	if (message?.type === "refresh-complete") {
		lastSharedRefreshResult = message;
		notifySessionListeners(message);
		return;
	}
	if (message?.type === "refresh-failed" || message?.type === "logout") {
		if (message.type === "refresh-failed") {
			lastSharedRefreshResult = message;
		}
		notifySessionListeners(message);
	}
});

export const subscribeToAuthSession = (listener: AuthSessionListener) => {
	sessionListeners.add(listener);
	return () => sessionListeners.delete(listener);
};

export const invalidateRefreshState = () => {
	lastSharedRefreshResult = failedRefreshResult();
};

export const broadcastLogout = () => {
	invalidateRefreshState();
	sessionChannel?.postMessage({ type: "logout" } satisfies AuthSessionMessage);
};

const publishRefreshResult = (result: SharedRefreshResult) => {
	lastSharedRefreshResult = result;
	sessionChannel?.postMessage(result satisfies AuthSessionMessage);
};

const getRefreshUrl = () => `${API_BASE_URL.replace(/\/+$/, "")}/auth/refresh`;

const performRefresh = async (): Promise<void> => {
	const abortController = new AbortController();
	const timeoutId = window.setTimeout(() => abortController.abort(), REFRESH_REQUEST_TIMEOUT_MS);

	try {
		const response = await fetch(getRefreshUrl(), {
			method: "POST",
			credentials: "include",
			headers: { "Content-Type": "application/json;charset=utf-8" },
			signal: abortController.signal,
		});
		const result = (await response.json()) as Result<TokenResponse>;
		if (!response.ok || result.status !== 0 || !result.data?.accessToken) {
			throw new Error(result.message || `Refresh request failed (${response.status})`);
		}
		writeAccessToken(result.data.accessToken);
	} catch (error) {
		if (abortController.signal.aborted) {
			throw new Error("Refresh request timed out");
		}
		throw error;
	} finally {
		window.clearTimeout(timeoutId);
	}
};

const performRefreshAndPublish = async (): Promise<void> => {
	try {
		await performRefresh();
		publishRefreshResult({
			type: "refresh-complete",
			completedAt: Date.now(),
		});
	} catch (error) {
		clearAccessToken();
		publishRefreshResult(failedRefreshResult());
		throw error;
	}
};

const withRefreshLock = async (): Promise<void> => {
	const lockManager = (navigator as LockNavigator).locks;
	if (!lockManager) {
		return performRefreshAndPublish();
	}

	const requestedAt = Date.now();
	const tokenAtRequest = readAccessToken();
	const abortController = new AbortController();
	let lockAcquired = false;
	const timeoutId = window.setTimeout(() => abortController.abort(), REFRESH_LOCK_TIMEOUT_MS);

	try {
		return await lockManager.request(AUTH_REFRESH_LOCK, { signal: abortController.signal }, async () => {
			lockAcquired = true;
			window.clearTimeout(timeoutId);

			// The cookie is updated before the lock is released; its broadcast may arrive later.
			const currentToken = readAccessToken();
			if (currentToken && currentToken !== tokenAtRequest) return;

			const sharedResult = lastSharedRefreshResult;
			if (sharedResult && sharedResult.completedAt >= requestedAt) {
				if (sharedResult.type === "refresh-complete" && readAccessToken()) {
					return;
				}
				throw new Error("Refresh failed in another tab");
			}

			return performRefreshAndPublish();
		});
	} catch (error) {
		if (!lockAcquired && abortController.signal.aborted) {
			throw new Error("Timed out waiting for another tab to refresh the session");
		}
		throw error;
	} finally {
		window.clearTimeout(timeoutId);
	}
};

export const requestAccessToken = (): Promise<void> => {
	if (!activeRefreshPromise) {
		activeRefreshPromise = withRefreshLock().finally(() => {
			activeRefreshPromise = null;
		});
	}
	return activeRefreshPromise;
};

export const startEarlySessionRefresh = () => {
	if (earlyRefreshState !== "idle") return;
	earlyRefreshState = "started";
	earlyRefreshPromise = requestAccessToken();
	void earlyRefreshPromise.catch(() => undefined);
};

export const consumeEarlySessionRefresh = (): Promise<void> => {
	if (earlyRefreshState === "started" && earlyRefreshPromise) {
		const refresh = earlyRefreshPromise;
		earlyRefreshPromise = null;
		earlyRefreshState = "consumed";
		return refresh;
	}

	earlyRefreshState = "consumed";
	return requestAccessToken();
};
