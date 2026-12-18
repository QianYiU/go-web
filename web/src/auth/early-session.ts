import { readAccessToken } from "./access-token-cookie";
import { startEarlySessionRefresh } from "./refresh-core";

if (import.meta.env.VITE_APP_USE_MOCK !== "true" && !readAccessToken()) {
	startEarlySessionRefresh();
}
