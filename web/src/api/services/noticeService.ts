import type { PaginatedResponse, PaginationParams } from "#/contracts/common";
import type { CreateNoticeInput, NoticeResponse, UpdateNoticeInput } from "#/contracts/settings";
import apiClient from "../apiClient";

export type NoticeItem = NoticeResponse;
export type CreateNoticeReq = CreateNoticeInput;
export type UpdateNoticeReq = UpdateNoticeInput;

const BASE = "/notice";

const list = (params?: PaginationParams) => apiClient.get<PaginatedResponse<NoticeItem>>({ url: BASE, params });
const findById = (id: string) => apiClient.get<NoticeItem>({ url: `${BASE}/${id}` });
const create = (data: CreateNoticeReq) => apiClient.post<NoticeItem>({ url: BASE, data });
const update = (id: string, data: UpdateNoticeReq) => apiClient.put<NoticeItem>({ url: `${BASE}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${BASE}/${id}` });

export default { list, findById, create, update, remove };
