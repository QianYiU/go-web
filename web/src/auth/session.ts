import userStore from "@/store/userStore";
import { readAccessToken } from "./access-token-cookie";
import {
	broadcastLogout,
	consumeEarlySessionRefresh,
	invalidateRefreshState,
	requestAccessToken,
	subscribeToAuthSession,
} from "./refresh-core";

subscribeToAuthSession((message) => {
	if (message.type === "logout" || message.type === "refresh-failed") {
		userStore.getState().actions.clearUserInfoAndToken();
	} else if (message.type === "refresh-complete") {
		userStore.getState().actions.syncSessionFromCookie();
	}
});

export const clearClientSession = (broadcast = false) => {
	userStore.getState().actions.clearUserInfoAndToken();
	if (broadcast) {
		broadcastLogout();
	} else {
		invalidateRefreshState();
	}
};

export const refreshAccessToken = async (): Promise<void> => {
	await requestAccessToken();
	// An in-progress sign-in publishes authentication after its profile request succeeds.
	const { actions, isAuthenticated } = userStore.getState();
	if (isAuthenticated) actions.syncSessionFromCookie();
};

export const restoreSession = async (): Promise<boolean> => {
	try {
		if (!readAccessToken()) {
			await consumeEarlySessionRefresh();
		}
		userStore.getState().actions.syncSessionFromCookie();
		const { default: userService } = await import("@/api/services/userService");
		const profile = await userService.getProfile({ includeAccess: true });
		userStore.getState().actions.setUserInfo(profile);
		return true;
	} catch {
		clearClientSession(false);
		return false;
	}
};
