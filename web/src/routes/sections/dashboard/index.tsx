import { GLOBAL_CONFIG } from "@/global-config";
import DashboardLayout from "@/layouts/dashboard";
import { useFilteredNavData } from "@/layouts/dashboard/nav/nav-data";
import LoginAuthGuard from "@/routes/components/login-auth-guard";
import { flattenTrees } from "@/utils/tree";
import { useTranslation } from "react-i18next";
import { matchRoutes, Navigate, type RouteObject } from "react-router";
import { getBackendDashboardRoutes } from "./backend";
import { getFrontendDashboardRoutes } from "./frontend";

const pages = GLOBAL_CONFIG.routerMode === "frontend" ? getFrontendDashboardRoutes() : getBackendDashboardRoutes();

function MissingHome() {
	const { t } = useTranslation();
	const available = useFilteredNavData()
		.flatMap(({ items }) => flattenTrees(items))
		.find(
			({ path, hidden, disabled, children }) =>
				!hidden &&
				!disabled &&
				!children?.length &&
				path.startsWith("/") &&
				!path.includes(":") &&
				matchRoutes(pages, path),
		);
	if (available) return <Navigate to={available.path} replace />;
	return <p className="py-12 text-center text-muted-foreground">{t("sys.login.noPages")}</p>;
}

// Newly registered accounts and custom roles may have no dashboard grant.
const home = GLOBAL_CONFIG.defaultRoute;
const missingHome = GLOBAL_CONFIG.routerMode === "backend" && !matchRoutes(pages, home);

export const dashboardRoutes: RouteObject[] = [
	{
		element: (
			<LoginAuthGuard>
				<DashboardLayout />
			</LoginAuthGuard>
		),
		children: [
			{ index: true, element: <Navigate to={home} replace /> },
			...pages,
			...(missingHome ? [{ path: home, element: <MissingHome /> }] : []),
		],
	},
];
