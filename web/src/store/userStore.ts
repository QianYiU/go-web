import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import type { UserInfo } from "#/entity";
import { StorageEnum } from "#/enum";
import { clearAccessToken, readAccessToken, writeAccessToken } from "@/auth/access-token-cookie";

type UserStore = {
	userInfo: Partial<UserInfo>;
	isAuthenticated: boolean;

	actions: {
		setUserInfo: (userInfo: UserInfo) => void;
		setAccessToken: (token: string) => void;
		syncSessionFromCookie: () => void;
		clearUserInfoAndToken: () => void;
	};
};

const useUserStore = create<UserStore>()(
	persist(
		(set) => ({
			userInfo: {},
			isAuthenticated: Boolean(readAccessToken()),
			actions: {
				setUserInfo: (userInfo) => {
					set({ userInfo });
				},
				setAccessToken: (token) => {
					writeAccessToken(token);
					set({ isAuthenticated: Boolean(readAccessToken()) });
				},
				syncSessionFromCookie: () => {
					set({ isAuthenticated: Boolean(readAccessToken()) });
				},
				clearUserInfoAndToken() {
					clearAccessToken();
					set({ userInfo: {}, isAuthenticated: false });
				},
			},
		}),
		{
			name: "userStore",
			version: 3,
			storage: createJSONStorage(() => localStorage),
			partialize: (state) => ({
				[StorageEnum.UserInfo]: state.userInfo,
			}),
			migrate: (persistedState) => {
				const persisted = persistedState as Partial<UserStore> | undefined;
				return {
					userInfo: persisted?.userInfo ?? {},
				};
			},
		},
	),
);

export const useUserInfo = () => useUserStore((state) => state.userInfo);
export const useIsAuthenticated = () => useUserStore((state) => state.isAuthenticated);
export const useUserPermissions = () => useUserStore((state) => state.userInfo.permissions || []);
export const useUserRoles = () => useUserStore((state) => state.userInfo.roles || []);
export const useUserActions = () => useUserStore((state) => state.actions);

export default useUserStore;
