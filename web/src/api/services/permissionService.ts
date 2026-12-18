import type { CreatePermissionInput, PermissionResponse, UpdatePermissionInput } from "#/contracts/access";
import apiClient from "../apiClient";

export type PermissionItem = PermissionResponse;
export type CreatePermissionReq = CreatePermissionInput;
export type UpdatePermissionReq = UpdatePermissionInput;

const BASE = "/permission";

const list = () => apiClient.get<PermissionItem[]>({ url: BASE });
const findById = (id: string) => apiClient.get<PermissionItem>({ url: `${BASE}/${id}` });
const create = (data: CreatePermissionReq) => apiClient.post<PermissionItem>({ url: BASE, data });
const update = (id: string, data: UpdatePermissionReq) => apiClient.put<PermissionItem>({ url: `${BASE}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${BASE}/${id}` });

export default { list, findById, create, update, remove };
