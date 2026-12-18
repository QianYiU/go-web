import { useMutation } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import userService, { type SignInReq } from "@/api/services/userService";
import { writeAccessToken } from "@/auth/access-token-cookie";
import { clearClientSession } from "@/auth/session";
import { useUserActions } from "@/store/userStore";

export const useSignIn = ({ reloadPage = false } = {}) => {
	const { setUserInfo, syncSessionFromCookie } = useUserActions();
	const { mutateAsync } = useMutation({
		scope: { id: "sign-in" },
		mutationFn: async (data: SignInReq) => {
			const { accessToken } = await userService.signin(data);
			writeAccessToken(accessToken);

			// The reload restores the real session before the backend routes are built.
			// Mock startup skips restore and uses the persisted profile.
			if (reloadPage && import.meta.env.VITE_APP_USE_MOCK !== "true") return;

			try {
				const profile = await userService.getProfile({ includeAccess: true });
				setUserInfo(profile);
				if (!reloadPage) syncSessionFromCookie();
			} catch (error) {
				clearClientSession();
				throw error;
			}
		},
		onError: (error) => {
			if (!isAxiosError(error)) {
				toast.error(error instanceof Error ? error.message : "Sign in failed", { position: "top-center" });
			}
		},
	});

	return mutateAsync;
};
