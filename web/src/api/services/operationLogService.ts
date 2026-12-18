import type { PaginatedResponse, PaginationParams } from "#/contracts/common";
import type { LogCleanupResponse, OperationLogResponse } from "#/contracts/log";
import apiClient from "../apiClient";

export type OperationLogItem = OperationLogResponse;

const BASE = "/operation-log";

const list = (params?: PaginationParams) => apiClient.get<PaginatedResponse<OperationLogItem>>({ url: BASE, params });
const remove = (id: string) => apiClient.delete<void>({ url: `${BASE}/${id}` });
const clean = () => apiClient.delete<LogCleanupResponse>({ url: `${BASE}/clean` });

export default { list, remove, clean };
