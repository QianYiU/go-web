import axios, { type AxiosError, type AxiosRequestConfig, type AxiosResponse } from "axios";
import { toast } from "sonner";
import type { Result } from "#/api";
import { ResultStatus } from "#/enum";
import { readAccessToken } from "@/auth/access-token-cookie";
import { clearClientSession, refreshAccessToken } from "@/auth/session";
import { GLOBAL_CONFIG } from "@/global-config";
import { t } from "@/locales/i18n";

type ApiRequestConfig = AxiosRequestConfig & { silent?: boolean };
type RetryableRequestConfig = ApiRequestConfig & { _retry?: boolean };
const NO_AUTO_REFRESH_PATHS = new Set([
	"/auth/login",
	"/auth/register",
	"/auth/signup",
	"/auth/refresh",
	"/auth/logout",
	"/auth/password-reset/code",
	"/auth/password-reset",
]);

const axiosInstance = axios.create({
	baseURL: GLOBAL_CONFIG.apiBaseUrl,
	timeout: 50000,
	withCredentials: true,
	headers: { "Content-Type": "application/json;charset=utf-8" },
});

axiosInstance.interceptors.request.use(
	(config) => {
		const accessToken = readAccessToken();
		if (accessToken) {
			config.headers.Authorization = `Bearer ${accessToken}`;
		} else {
			config.headers.delete("Authorization");
		}
		return config;
	},
	(error) => Promise.reject(error),
);

axiosInstance.interceptors.response.use(
	(res: AxiosResponse<Result<any>>) => {
		if (res.status === 204 || !res.data) return undefined;
		if (res.config.responseType === "blob") return res.data;
		const { status, data, message } = res.data;
		if (status === ResultStatus.SUCCESS) {
			return data;
		}
		throw new Error(message || t("sys.api.apiRequestFailed"));
	},
	async (error: AxiosError<Result>) => {
		const response = error.response;
		const originalConfig = error.config as RetryableRequestConfig | undefined;
		const requestPath = originalConfig?.url?.split("?")[0] ?? "";

		if (
			response?.status === 401 &&
			originalConfig &&
			!originalConfig._retry &&
			!NO_AUTO_REFRESH_PATHS.has(requestPath)
		) {
			originalConfig._retry = true;
			try {
				await refreshAccessToken();
				return axiosInstance.request(originalConfig);
			} catch {
				clearClientSession(true);
			}
		}

		const errMsg =
			response?.status === 409
				? `${t("sys.api.conflictMessage")} ${response.data?.message ?? ""}`
				: response?.data?.message || error.message || t("sys.api.errorMessage");
		if (!originalConfig?.silent) toast.error(errMsg, { position: "top-center" });
		return Promise.reject(error);
	},
);

class APIClient {
	get<T = unknown>(config: ApiRequestConfig): Promise<T> {
		return this.request<T>({ ...config, method: "GET" });
	}
	post<T = unknown>(config: ApiRequestConfig): Promise<T> {
		return this.request<T>({ ...config, method: "POST" });
	}
	put<T = unknown>(config: ApiRequestConfig): Promise<T> {
		return this.request<T>({ ...config, method: "PUT" });
	}
	delete<T = unknown>(config: ApiRequestConfig): Promise<T> {
		return this.request<T>({ ...config, method: "DELETE" });
	}
	request<T = unknown>(config: ApiRequestConfig): Promise<T> {
		return axiosInstance.request<unknown, T>(config);
	}
}

export default new APIClient();
