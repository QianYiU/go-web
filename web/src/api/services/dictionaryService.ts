import type {
	CreateDictItemInput,
	CreateDictTypeInput,
	DictItemResponse,
	DictTypeResponse,
	UpdateDictItemInput,
	UpdateDictTypeInput,
} from "#/contracts/settings";
import apiClient from "../apiClient";

export type DictTypeItem = DictTypeResponse;
export type DictDataItem = DictItemResponse;
export type CreateDictTypeReq = CreateDictTypeInput;
export type UpdateDictTypeReq = UpdateDictTypeInput;
export type CreateDictDataReq = CreateDictItemInput;
export type UpdateDictDataReq = UpdateDictItemInput;

const BASE = "/dictionary";

const listTypes = () => apiClient.get<DictTypeItem[]>({ url: `${BASE}/type` });
const findTypeById = (id: string) => apiClient.get<DictTypeItem>({ url: `${BASE}/type/${id}` });
const createType = (data: CreateDictTypeReq) => apiClient.post<DictTypeItem>({ url: `${BASE}/type`, data });
const updateType = (id: string, data: UpdateDictTypeReq) => apiClient.put<DictTypeItem>({ url: `${BASE}/type/${id}`, data });
const removeType = (id: string) => apiClient.delete({ url: `${BASE}/type/${id}` });
const getByCode = (code: string) => apiClient.get<DictTypeItem>({ url: `${BASE}/code/${code}` });

const listItems = (typeId: string) => apiClient.get<DictDataItem[]>({ url: `${BASE}/item/type/${typeId}` });
const createItem = (data: CreateDictDataReq) => apiClient.post<DictDataItem>({ url: `${BASE}/item`, data });
const updateItem = (id: string, data: UpdateDictDataReq) => apiClient.put<DictDataItem>({ url: `${BASE}/item/${id}`, data });
const removeItem = (id: string) => apiClient.delete({ url: `${BASE}/item/${id}` });

export default { listTypes, findTypeById, createType, updateType, removeType, getByCode, listItems, createItem, updateItem, removeItem };
