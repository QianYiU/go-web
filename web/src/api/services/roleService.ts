import type {
	CreateRoleInput,
	RoleAccessInput,
	RoleAccessResponse,
	RoleResponse,
	UpdateRoleInput,
} from "#/contracts/access";
import apiClient from "../apiClient";

export type RoleItem = RoleResponse;
export type CreateRoleReq = CreateRoleInput;
export type UpdateRoleReq = UpdateRoleInput;
export type RoleAccessReq = RoleAccessInput;
export type RoleAccessRes = RoleAccessResponse;

const BASE = "/role";

const list = () => apiClient.get<RoleItem[]>({ url: BASE });
const findById = (id: string) => apiClient.get<RoleItem>({ url: `${BASE}/${id}` });
const create = (data: CreateRoleReq) => apiClient.post<RoleItem>({ url: BASE, data });
const update = (id: string, data: UpdateRoleReq) => apiClient.put<RoleItem>({ url: `${BASE}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${BASE}/${id}` });
const getAccess = (id: string) => apiClient.get<RoleAccessRes>({ url: `${BASE}/${id}/access` });
const updateAccess = (id: string, data: RoleAccessReq) => apiClient.put<RoleAccessRes>({ url: `${BASE}/${id}/access`, data });

export default { list, findById, create, update, remove, getAccess, updateAccess };
