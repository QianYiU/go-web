import { Navigate, type RouteObject } from "react-router";
import useUserStore from "@/store/userStore";
import { authRoutes } from "./auth";
import { dashboardRoutes } from "./dashboard";
import { mainRoutes } from "./main";

function NoMatchRedirect() {
	const isAuthenticated = useUserStore((state) => state.isAuthenticated);
	return <Navigate to={isAuthenticated ? "/404" : "/auth/login"} replace />;
}

export const routesSection: RouteObject[] = [
	// Auth
	...authRoutes,
	// Dashboard
	...dashboardRoutes,
	// Main
	...mainRoutes,
	// No Match
	{ path: "*", element: <NoMatchRedirect /> },
];
