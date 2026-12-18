import type { PaginatedResponse, PaginationParams } from "#/contracts/common";
import type { LogCleanupResponse, LoginLogResponse } from "#/contracts/log";
import apiClient from "../apiClient";

export type LoginLogItem = LoginLogResponse;

const BASE = "/login-log";

const list = (params?: PaginationParams) => apiClient.get<PaginatedResponse<LoginLogItem>>({ url: BASE, params });
const remove = (id: string) => apiClient.delete<void>({ url: `${BASE}/${id}` });
const clean = () => apiClient.delete<LogCleanupResponse>({ url: `${BASE}/clean` });

export default { list, remove, clean };
