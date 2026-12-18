import type { CreateSysConfigInput, SysConfigResponse, UpdateSysConfigInput } from "#/contracts/settings";
import apiClient from "../apiClient";

export type SysConfigItem = SysConfigResponse;
export type CreateSysConfigReq = CreateSysConfigInput;
export type UpdateSysConfigReq = UpdateSysConfigInput;

const BASE = "/sys-config";

const list = () => apiClient.get<SysConfigItem[]>({ url: BASE });
const findById = (id: string) => apiClient.get<SysConfigItem>({ url: `${BASE}/${id}` });
const findByKey = (key: string) => apiClient.get<SysConfigItem>({ url: `${BASE}/key/${key}` });
const create = (data: CreateSysConfigReq) => apiClient.post<SysConfigItem>({ url: BASE, data });
const update = (id: string, data: UpdateSysConfigReq) => apiClient.put<SysConfigItem>({ url: `${BASE}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${BASE}/${id}` });

export default { list, findById, findByKey, create, update, remove };
