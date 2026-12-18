import useUserStore from "@/store/userStore";
import type { MenuMetaInfo, MenuTree } from "@/types/entity";
import { PermissionType } from "@/types/enum";
import type { RouteObject } from "react-router";
import { Navigate } from "react-router";
import { Component } from "./utils";

/**
 * Normalize backend component path to frontend lazy-load path.
 * Backend stores: "dashboard/workbench/index" or "dashboard/workbench"
 * Frontend expects: "/pages/dashboard/workbench"
 */
const normalizeComponent = (component?: string | null): string | undefined => {
	if (!component) return undefined;
	let p = component;
	if (!p.startsWith("/pages/")) {
		p = p.startsWith("/") ? `/pages${p}` : `/pages/${p}`;
	}
	p = p.replace(/\/index$/, "");
	return p;
};

const getRoutePath = (menuPath?: string | null, parentPath?: string | null) => {
	const menuPathArr = menuPath?.split("/").filter(Boolean) || [];
	const parentPathArr = parentPath?.split("/").filter(Boolean) || [];
	return menuPathArr.slice(parentPathArr.length).join("/");
};

const generateProps = (metaInfo: MenuMetaInfo) => {
	const props: any = {};
	if (metaInfo.externalLink) {
		props.src = metaInfo.externalLink?.toString() || "";
	}
	return props;
};

const convertToRoute = (items: MenuTree[], parent?: MenuTree): RouteObject[] => {
	const routes: RouteObject[] = [];

	const processItem = (item: MenuTree) => {
		if (item.type === PermissionType.GROUP) {
			for (const child of item.children || []) {
				processItem(child);
			}
		}

		if (item.type === PermissionType.CATALOGUE) {
			const children = item.children || [];
			if (children.length > 0) {
				const firstChild = children[0];
				if (firstChild.path) {
					routes.push({
						path: getRoutePath(item.path, parent?.path),
						children: [
							{
								index: true,
								element: <Navigate to={getRoutePath(firstChild.path, item.path)} replace />,
							},
							...convertToRoute(children, item),
						],
					});
				}
			}
		}

		if (item.type === PermissionType.MENU) {
			const props = generateProps(item);
			routes.push({
				path: getRoutePath(item.path, parent?.path),
				element: Component(normalizeComponent(item.component), props),
			});
		}
	};

	for (const item of items) {
		processItem(item);
	}
	return routes;
};

export function getBackendDashboardRoutes() {
	const menu = useUserStore.getState().userInfo.menu || [];
	return convertToRoute(menu);
}
