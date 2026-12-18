import type { OnlineUserResponse } from "#/contracts/account";
import type { PaginatedResponse, PaginationParams } from "#/contracts/common";
import apiClient from "../apiClient";

export type OnlineUserItem = OnlineUserResponse;

const BASE = "/online-user";

const page = (params?: PaginationParams) =>
	apiClient.get<PaginatedResponse<OnlineUserItem>>({ url: `${BASE}/page`, params });
const kickout = (sessionId: string) => apiClient.delete<{ message: string }>({ url: `${BASE}/${sessionId}` });

export default { page, kickout };
