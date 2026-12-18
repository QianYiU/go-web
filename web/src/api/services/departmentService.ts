import type { CreateDepartmentInput, DepartmentResponse, UpdateDepartmentInput } from "#/contracts/organization";
import apiClient from "../apiClient";

export type DepartmentItem = DepartmentResponse;
export type CreateDepartmentReq = CreateDepartmentInput;
export type UpdateDepartmentReq = UpdateDepartmentInput;

const BASE = "/department";

const tree = () => apiClient.get<DepartmentItem[]>({ url: BASE });
const list = () => apiClient.get<DepartmentItem[]>({ url: `${BASE}/list` });
const findById = (id: string) => apiClient.get<DepartmentItem>({ url: `${BASE}/${id}` });
const create = (data: CreateDepartmentReq) => apiClient.post<DepartmentItem>({ url: BASE, data });
const update = (id: string, data: UpdateDepartmentReq) => apiClient.put<DepartmentItem>({ url: `${BASE}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${BASE}/${id}` });

export default { tree, list, findById, create, update, remove };
