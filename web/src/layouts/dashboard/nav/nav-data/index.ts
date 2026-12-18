import type { NavItemDataProps, NavProps } from "@/components/nav/types";
import { GLOBAL_CONFIG } from "@/global-config";
import { useUserInfo, useUserPermissions } from "@/store/userStore";
import { checkAny } from "@/utils";
import { useMemo } from "react";
import { convertMenuToNavData } from "./nav-data-backend";
import { frontendNavData } from "./nav-data-frontend";

const filterItems = (items: NavItemDataProps[], permissions: string[]): NavItemDataProps[] => {
	return items
		.map((item) => ({ ...item, children: item.children ? [...item.children] : undefined }))
		.filter((item) => {
			const hasPermission = item.auth ? checkAny(item.auth, permissions) : true;

			if (item.children?.length) {
				const filteredChildren = filterItems(item.children, permissions);
				if (filteredChildren.length === 0) return false;
				item.children = filteredChildren;
			}

			return hasPermission;
		});
};

const filterNavData = (navData: NavProps["data"], permissions: string[]) => {
	return navData
		.map((group) => {
			const filteredItems = filterItems(group.items, permissions);
			if (filteredItems.length === 0) return null;
			return { ...group, items: filteredItems };
		})
		.filter((group): group is NonNullable<typeof group> => group !== null);
};

export const useFilteredNavData = () => {
	const permissions = useUserPermissions();
	const userInfo = useUserInfo();
	const permissionCodes = useMemo(() => permissions.map((p) => p.code), [permissions]);

	const navData = useMemo(() => {
		if (GLOBAL_CONFIG.routerMode === "backend") {
			return convertMenuToNavData(userInfo.menu || []);
		}
		return frontendNavData;
	}, [userInfo.menu]);

	const filteredNavData = useMemo(() => filterNavData(navData, permissionCodes), [navData, permissionCodes]);
	return filteredNavData;
};
