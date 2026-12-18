import type { CreateMenuInput, MenuResponse, UpdateMenuInput } from "#/contracts/access";
import apiClient from "../apiClient";

export type MenuItem = MenuResponse;
export type CreateMenuReq = CreateMenuInput;
export type UpdateMenuReq = UpdateMenuInput;

const BASE = "/menu";

const tree = () => apiClient.get<MenuItem[]>({ url: BASE });
const treeAll = () => apiClient.get<MenuItem[]>({ url: `${BASE}/all` });
const findById = (id: string) => apiClient.get<MenuItem>({ url: `${BASE}/${id}` });
const create = (data: CreateMenuReq) => apiClient.post<MenuItem>({ url: BASE, data });
const update = (id: string, data: UpdateMenuReq) => apiClient.put<MenuItem>({ url: `${BASE}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${BASE}/${id}` });

export default { tree, treeAll, findById, create, update, remove };

