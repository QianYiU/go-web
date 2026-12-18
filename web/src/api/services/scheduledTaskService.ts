import type { PaginatedResponse, PaginationParams } from "#/contracts/common";
import type {
	CreateScheduledTaskInput,
	ScheduledTaskHandlerMetadata,
	ScheduledTaskPreviewInput,
	ScheduledTaskPreviewResponse,
	ScheduledTaskResponse,
	ScheduledTaskRunResponse,
	ScheduledTaskRunStatus,
	ScheduledTaskTriggerType,
	UpdateScheduledTaskInput,
} from "#/contracts/scheduled-task";
import apiClient from "../apiClient";

export type ScheduledTaskListParams = PaginationParams & {
	status?: number;
	handlerKey?: string;
};

export type ScheduledTaskRunListParams = PaginationParams & {
	taskId?: string;
	status?: ScheduledTaskRunStatus;
	triggerType?: ScheduledTaskTriggerType;
	startedFrom?: string;
	startedTo?: string;
};

const TASK_BASE = "/scheduled-task";
const RUN_BASE = "/scheduled-task-run";

const list = (params?: ScheduledTaskListParams) =>
	apiClient.get<PaginatedResponse<ScheduledTaskResponse>>({ url: TASK_BASE, params });
const findById = (id: string) => apiClient.get<ScheduledTaskResponse>({ url: `${TASK_BASE}/${id}` });
const create = (data: CreateScheduledTaskInput) => apiClient.post<ScheduledTaskResponse>({ url: TASK_BASE, data });
const update = (id: string, data: UpdateScheduledTaskInput) =>
	apiClient.put<ScheduledTaskResponse>({ url: `${TASK_BASE}/${id}`, data });
const updateStatus = (id: string, status: number, expectedVersion: number) =>
	apiClient.put<ScheduledTaskResponse>({ url: `${TASK_BASE}/${id}/status`, data: { status, expectedVersion } });
const runNow = (id: string, idempotencyKey: string) =>
	apiClient.post<ScheduledTaskRunResponse>({
		url: `${TASK_BASE}/${id}/run`,
		headers: { "Idempotency-Key": idempotencyKey },
	});
const remove = (id: string, expectedVersion: number) =>
	apiClient.delete({ url: `${TASK_BASE}/${id}`, params: { expectedVersion } });
const handlers = () => apiClient.get<ScheduledTaskHandlerMetadata[]>({ url: `${TASK_BASE}/handlers` });
const preview = (data: ScheduledTaskPreviewInput) =>
	apiClient.post<ScheduledTaskPreviewResponse>({ url: `${TASK_BASE}/preview`, data });

const listRuns = (params?: ScheduledTaskRunListParams) =>
	apiClient.get<PaginatedResponse<ScheduledTaskRunResponse>>({ url: RUN_BASE, params });
const findRunById = (id: string) => apiClient.get<ScheduledTaskRunResponse>({ url: `${RUN_BASE}/${id}` });
const removeRun = (id: string) => apiClient.delete({ url: `${RUN_BASE}/${id}` });
const cleanRuns = () => apiClient.delete<number>({ url: `${RUN_BASE}/clean` });

export default {
	list,
	findById,
	create,
	update,
	updateStatus,
	runNow,
	remove,
	handlers,
	preview,
	listRuns,
	findRunById,
	removeRun,
	cleanRuns,
};
