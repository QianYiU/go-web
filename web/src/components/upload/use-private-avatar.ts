import fileService, { privateFileDownloadPath } from "@/api/services/fileService";
import { useIsAuthenticated, useUserInfo } from "@/store/userStore";
import { useEffect, useState } from "react";

type LoadedAvatar = { source: string; userId: string; objectUrl: string };

/** Fetches only the current user's stored avatar, releasing its object URL on every change. */
export function usePrivateAvatar(source?: string): string | undefined {
	const userId = useUserInfo().id;
	const authenticated = useIsAuthenticated();
	const [loaded, setLoaded] = useState<LoadedAvatar | null>(null);
	const downloadPath = source ? privateFileDownloadPath(source) : null;

	useEffect(() => {
		if (!source || !downloadPath || !userId || !authenticated) return;
		const controller = new AbortController();
		let objectUrl: string | undefined;
		void fileService
			.loadPrivateImage(downloadPath, controller.signal)
			.then((blob) => {
				if (controller.signal.aborted) return;
				if (!["image/jpeg", "image/png", "image/gif", "image/webp"].includes(blob.type)) return;
				objectUrl = URL.createObjectURL(blob);
				setLoaded({ source, userId, objectUrl });
			})
			.catch(() => {
				// A missing or unauthorized old avatar uses the caller's fallback.
			});
		return () => {
			controller.abort();
			if (objectUrl) URL.revokeObjectURL(objectUrl);
		};
	}, [source, downloadPath, userId, authenticated]);

	if (!source) return undefined;
	if (!downloadPath) return source;
	return authenticated && loaded?.source === source && loaded.userId === userId ? loaded.objectUrl : undefined;
}
