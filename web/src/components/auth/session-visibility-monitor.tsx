import { useEffect, useRef } from "react";
import userService from "@/api/services/userService";
import { useIsAuthenticated } from "@/store/userStore";

const VISIBILITY_CHECK_THROTTLE_MS = 5_000;

export default function SessionVisibilityMonitor() {
	const isAuthenticated = useIsAuthenticated();
	const lastCheckedAt = useRef(0);
	const inFlight = useRef(false);

	useEffect(() => {
		if (!isAuthenticated) return;

		const checkSession = async () => {
			if (document.visibilityState !== "visible" || inFlight.current) return;

			const now = Date.now();
			if (now - lastCheckedAt.current < VISIBILITY_CHECK_THROTTLE_MS) return;
			lastCheckedAt.current = now;
			inFlight.current = true;

			try {
				await userService.getProfile();
			} catch {
				// Authentication failures are handled by the API client.
			} finally {
				inFlight.current = false;
			}
		};

		document.addEventListener("visibilitychange", checkSession);
		return () => {
			document.removeEventListener("visibilitychange", checkSession);
		};
	}, [isAuthenticated]);

	return null;
}
