import type { CreatePositionInput, PositionResponse, UpdatePositionInput } from "#/contracts/organization";
import apiClient from "../apiClient";

export type PositionItem = PositionResponse;
export type CreatePositionReq = CreatePositionInput;
export type UpdatePositionReq = UpdatePositionInput;

const BASE = "/position";

const list = () => apiClient.get<PositionItem[]>({ url: BASE });
const findById = (id: string) => apiClient.get<PositionItem>({ url: `${BASE}/${id}` });
const create = (data: CreatePositionReq) => apiClient.post<PositionItem>({ url: BASE, data });
const update = (id: string, data: UpdatePositionReq) => apiClient.put<PositionItem>({ url: `${BASE}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${BASE}/${id}` });

export default { list, findById, create, update, remove };
