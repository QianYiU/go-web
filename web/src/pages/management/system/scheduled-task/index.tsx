import { useMutation, useQuery } from "@tanstack/react-query";
import { DatePicker, Popconfirm, Select, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import type {
	CreateScheduledTaskInput,
	ScheduledTaskResponse,
	ScheduledTaskRunResponse,
	ScheduledTaskRunStatus,
	ScheduledTaskTriggerType,
	UpdateScheduledTaskInput,
} from "#/contracts/scheduled-task";
import scheduledTaskService from "@/api/services/scheduledTaskService";
import { AuthGuard } from "@/components/auth/auth-guard";
import { useAuthCheck } from "@/components/auth/use-auth";
import { Icon } from "@/components/icon";
import { queryClient } from "@/lib/query-client";
import { Badge } from "@/ui/badge";
import { Button } from "@/ui/button";
import { Card, CardContent, CardHeader } from "@/ui/card";
import { Input } from "@/ui/input";
import { Switch } from "@/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/ui/tabs";
import { RunDetailDrawer } from "./run-detail-drawer";
import { ScheduledTaskForm } from "./scheduled-task-form";

const { RangePicker } = DatePicker;

const runBadgeVariant = {
	QUEUED: "warning",
	RUNNING: "info",
	SUCCESS: "success",
	FAILED: "error",
	SKIPPED: "default",
} as const;

function formatDate(value: string | null) {
	return value ? new Date(value).toLocaleString() : "-";
}

export default function ScheduledTaskPage() {
	const { t } = useTranslation();
	const { checkAll } = useAuthCheck();
	const cleanupPermissions = ["operation-log:delete", "login-log:delete"];
	const canManageCleanup = checkAll(cleanupPermissions);
	const taskPermissions = (task: ScheduledTaskResponse, permission: string) =>
		task.handlerKey === "audit.cleanup-logs" ? [permission, ...cleanupPermissions] : [permission];
	const [activeTab, setActiveTab] = useState("tasks");
	const [taskPage, setTaskPage] = useState(1);
	const [taskPageSize, setTaskPageSize] = useState(10);
	const [taskKeyword, setTaskKeyword] = useState("");
	const [taskStatus, setTaskStatus] = useState<number | undefined>();
	const [runPage, setRunPage] = useState(1);
	const [runPageSize, setRunPageSize] = useState(10);
	const [runKeyword, setRunKeyword] = useState("");
	const [runTaskId, setRunTaskId] = useState<string | undefined>();
	const [runStatus, setRunStatus] = useState<ScheduledTaskRunStatus | undefined>();
	const [triggerType, setTriggerType] = useState<ScheduledTaskTriggerType | undefined>();
	const [startedFrom, setStartedFrom] = useState<string | undefined>();
	const [startedTo, setStartedTo] = useState<string | undefined>();
	const [formOpen, setFormOpen] = useState(false);
	const [editingTask, setEditingTask] = useState<ScheduledTaskResponse | null>(null);
	const runKeys = useRef(new Map<string, string>());
	const [detailRun, setDetailRun] = useState<ScheduledTaskRunResponse | null>(null);

	const handlersQuery = useQuery({ queryKey: ["scheduled-task-handlers"], queryFn: scheduledTaskService.handlers });
	const tasksQuery = useQuery({
		queryKey: ["scheduled-tasks", taskPage, taskPageSize, taskKeyword, taskStatus],
		queryFn: () =>
			scheduledTaskService.list({
				page: taskPage,
				pageSize: taskPageSize,
				keyword: taskKeyword || undefined,
				status: taskStatus,
			}),
		refetchInterval: (query) => (query.state.data?.list.some((task) => task.syncStatus === "PENDING") ? 3_000 : false),
	});
	const runsQuery = useQuery({
		queryKey: [
			"scheduled-task-runs",
			runPage,
			runPageSize,
			runKeyword,
			runTaskId,
			runStatus,
			triggerType,
			startedFrom,
			startedTo,
		],
		queryFn: () =>
			scheduledTaskService.listRuns({
				page: runPage,
				pageSize: runPageSize,
				keyword: runKeyword || undefined,
				taskId: runTaskId,
				status: runStatus,
				triggerType,
				startedFrom,
				startedTo,
			}),
		refetchInterval: (query) =>
			query.state.data?.list.some((run) => run.status === "QUEUED" || run.status === "RUNNING") ? 3_000 : false,
	});

	const handlerNameByKey = useMemo(
		() => new Map((handlersQuery.data ?? []).map((handler) => [handler.key, handler.name])),
		[handlersQuery.data],
	);

	const closeForm = () => {
		setFormOpen(false);
		setEditingTask(null);
	};

	const createMutation = useMutation({
		mutationFn: scheduledTaskService.create,
		onSuccess: () => {
			toast.success(t("scheduledTask.messages.created"));
			queryClient.invalidateQueries({ queryKey: ["scheduled-tasks"] });
			closeForm();
		},
	});
	const updateMutation = useMutation({
		mutationFn: ({ id, payload }: { id: string; payload: UpdateScheduledTaskInput }) =>
			scheduledTaskService.update(id, payload),
		onSuccess: () => {
			toast.success(t("scheduledTask.messages.updated"));
			queryClient.invalidateQueries({ queryKey: ["scheduled-tasks"] });
			closeForm();
		},
		onError: () => {
			void queryClient.invalidateQueries({ queryKey: ["scheduled-tasks"] });
		},
	});
	const statusMutation = useMutation({
		mutationFn: ({ id, status, expectedVersion }: { id: string; status: number; expectedVersion: number }) =>
			scheduledTaskService.updateStatus(id, status, expectedVersion),
		onSuccess: () => {
			toast.success(t("scheduledTask.messages.statusChanged"));
			queryClient.invalidateQueries({ queryKey: ["scheduled-tasks"] });
		},
		onError: () => {
			void queryClient.invalidateQueries({ queryKey: ["scheduled-tasks"] });
		},
	});
	const runMutation = useMutation({
		mutationFn: ({ id, key }: { id: string; key: string }) => scheduledTaskService.runNow(id, key),
		onSuccess: (_, { id }) => {
			runKeys.current.delete(id);
			toast.success(t("scheduledTask.messages.queued"));
			queryClient.invalidateQueries({ queryKey: ["scheduled-task-runs"] });
		},
	});
	const deleteMutation = useMutation({
		mutationFn: (task: ScheduledTaskResponse) => scheduledTaskService.remove(task.id, task.version),
		onSuccess: () => {
			toast.success(t("scheduledTask.messages.deleted"));
			queryClient.invalidateQueries({ queryKey: ["scheduled-tasks"] });
		},
		onError: () => {
			void queryClient.invalidateQueries({ queryKey: ["scheduled-tasks"] });
		},
	});
	const deleteRunMutation = useMutation({
		mutationFn: scheduledTaskService.removeRun,
		onSuccess: () => {
			toast.success(t("scheduledTask.messages.runDeleted"));
			queryClient.invalidateQueries({ queryKey: ["scheduled-task-runs"] });
		},
	});
	const cleanRunsMutation = useMutation({
		mutationFn: scheduledTaskService.cleanRuns,
		onSuccess: (count) => {
			toast.success(t("scheduledTask.messages.runsCleaned", { count }));
			queryClient.invalidateQueries({ queryKey: ["scheduled-task-runs"] });
		},
	});

	const openCreate = () => {
		setEditingTask(null);
		setFormOpen(true);
	};
	const openEdit = (task: ScheduledTaskResponse) => {
		setEditingTask(task);
		setFormOpen(true);
	};
	const openRuns = (task: ScheduledTaskResponse) => {
		setRunTaskId(task.id);
		setRunPage(1);
		setActiveTab("runs");
	};
	const saveTask = (payload: CreateScheduledTaskInput) => {
		if (editingTask)
			updateMutation.mutate({ id: editingTask.id, payload: { ...payload, expectedVersion: editingTask.version } });
		else createMutation.mutate(payload);
	};

	const taskColumns: ColumnsType<ScheduledTaskResponse> = [
		{
			title: t("scheduledTask.fields.name"),
			dataIndex: "name",
			width: 190,
			render: (name, task) => (
				<div>
					<div className="font-medium">{name}</div>
					<div className="mt-0.5 max-w-56 truncate text-xs text-muted-foreground">{task.description || task.id}</div>
				</div>
			),
		},
		{
			title: t("scheduledTask.fields.handler"),
			dataIndex: "handlerKey",
			width: 220,
			render: (key) => (
				<div>
					<div>{handlerNameByKey.get(key) ?? key}</div>
					<code className="text-xs text-muted-foreground">{key}</code>
				</div>
			),
		},
		{
			title: t("scheduledTask.fields.schedule"),
			key: "schedule",
			width: 190,
			render: (_, task) => (
				<div>
					<code className="rounded bg-muted px-1.5 py-0.5 text-xs">{task.cronExpression}</code>
					<div className="mt-1 text-xs text-muted-foreground">{task.timezone}</div>
				</div>
			),
		},
		{
			title: t("scheduledTask.fields.status"),
			dataIndex: "status",
			width: 100,
			align: "center",
			render: (status, task) => (
				<AuthGuard
					checkAll={taskPermissions(task, "scheduled-task:update")}
					fallback={
						<Badge variant={status === 1 ? "success" : "default"}>
							{status === 1 ? t("scheduledTask.status.enabled") : t("scheduledTask.status.disabled")}
						</Badge>
					}
				>
					<Switch
						checked={status === 1}
						disabled={statusMutation.isPending}
						onCheckedChange={(checked) =>
							statusMutation.mutate({ id: task.id, status: checked ? 1 : 0, expectedVersion: task.version })
						}
					/>
				</AuthGuard>
			),
		},
		{
			title: t("scheduledTask.fields.syncStatus"),
			dataIndex: "syncStatus",
			width: 120,
			render: (status: ScheduledTaskResponse["syncStatus"]) => (
				<Badge variant={status === "SYNCED" ? "success" : status === "FAILED" ? "error" : "warning"}>
					{t(`scheduledTask.syncStatus.${status}`)}
				</Badge>
			),
		},
		{
			title: t("scheduledTask.fields.lastResult"),
			key: "lastResult",
			width: 175,
			render: (_, task) => (
				<div>
					{task.lastRunStatus ? (
						<Badge variant={runBadgeVariant[task.lastRunStatus]}>
							{t(`scheduledTask.runStatus.${task.lastRunStatus}`)}
						</Badge>
					) : (
						"-"
					)}
					<div className="mt-1 text-xs text-muted-foreground">{formatDate(task.lastRunAt)}</div>
				</div>
			),
		},
		{
			title: t("scheduledTask.fields.nextRun"),
			dataIndex: "nextRunAt",
			width: 170,
			render: formatDate,
		},
		{
			title: t("scheduledTask.fields.actions"),
			key: "actions",
			fixed: "right",
			width: 190,
			align: "center",
			render: (_, task) => (
				<div className="flex justify-center gap-1">
					<AuthGuard checkAll={taskPermissions(task, "scheduled-task:run")}>
						<Button
							title={t("scheduledTask.actions.runNow")}
							variant="ghost"
							size="icon"
							disabled={runMutation.isPending}
							onClick={() => {
								const key = runKeys.current.get(task.id) ?? crypto.randomUUID();
								runKeys.current.set(task.id, key);
								runMutation.mutate({ id: task.id, key });
							}}
						>
							<Icon icon="solar:play-circle-bold-duotone" size={18} />
						</Button>
					</AuthGuard>
					<AuthGuard checkAll={taskPermissions(task, "scheduled-task:update")}>
						<Button title={t("scheduledTask.actions.edit")} variant="ghost" size="icon" onClick={() => openEdit(task)}>
							<Icon icon="solar:pen-bold-duotone" size={18} />
						</Button>
					</AuthGuard>
					<AuthGuard check="scheduled-task-run:view">
						<Button title={t("scheduledTask.actions.logs")} variant="ghost" size="icon" onClick={() => openRuns(task)}>
							<Icon icon="solar:history-bold-duotone" size={18} />
						</Button>
					</AuthGuard>
					<AuthGuard checkAll={taskPermissions(task, "scheduled-task:delete")}>
						<Popconfirm title={t("scheduledTask.confirm.deleteTask")} onConfirm={() => deleteMutation.mutate(task)}>
							<Button title={t("scheduledTask.actions.delete")} variant="ghost" size="icon">
								<Icon icon="mingcute:delete-2-fill" size={18} className="text-error!" />
							</Button>
						</Popconfirm>
					</AuthGuard>
				</div>
			),
		},
	];

	const runColumns: ColumnsType<ScheduledTaskRunResponse> = [
		{
			title: t("scheduledTask.fields.task"),
			dataIndex: "taskName",
			width: 190,
			render: (name, run) => (
				<div>
					<div className="font-medium">{name}</div>
					<code className="text-xs text-muted-foreground">{run.handlerKey}</code>
				</div>
			),
		},
		{
			title: t("scheduledTask.fields.trigger"),
			dataIndex: "triggerType",
			width: 110,
			render: (value) => t(`scheduledTask.trigger.${value}`),
		},
		{
			title: t("scheduledTask.fields.status"),
			dataIndex: "status",
			width: 100,
			render: (value) => (
				<Badge variant={runBadgeVariant[value as ScheduledTaskRunStatus]}>
					{t(`scheduledTask.runStatus.${value}`)}
				</Badge>
			),
		},
		{ title: t("scheduledTask.fields.scheduledAt"), dataIndex: "scheduledAt", width: 170, render: formatDate },
		{ title: t("scheduledTask.fields.startedAt"), dataIndex: "startedAt", width: 170, render: formatDate },
		{
			title: t("scheduledTask.fields.duration"),
			dataIndex: "durationMs",
			width: 100,
			align: "right",
			render: (value) => (value == null ? "-" : `${value} ms`),
		},
		{
			title: t("scheduledTask.fields.error"),
			key: "error",
			width: 220,
			ellipsis: true,
			render: (_, run) => run.errorMessage ?? run.skipReason ?? "-",
		},
		{
			title: t("scheduledTask.fields.actions"),
			key: "actions",
			fixed: "right",
			width: 90,
			align: "center",
			render: (_, run) => (
				<div className="flex justify-center gap-1">
					<Button variant="ghost" size="icon" onClick={() => setDetailRun(run)}>
						<Icon icon="solar:eye-bold-duotone" size={18} />
					</Button>
					<AuthGuard check="scheduled-task-run:delete">
						{run.triggerType !== "MANUAL" && ["SUCCESS", "FAILED", "SKIPPED"].includes(run.status) ? (
							<Popconfirm
								title={t("scheduledTask.confirm.deleteRun")}
								onConfirm={() => deleteRunMutation.mutate(run.id)}
							>
								<Button variant="ghost" size="icon">
									<Icon icon="mingcute:delete-2-fill" size={18} className="text-error!" />
								</Button>
							</Popconfirm>
						) : null}
					</AuthGuard>
				</div>
			),
		},
	];

	return (
		<Card>
			<CardHeader className="border-b">
				<div className="flex flex-col justify-between gap-4 lg:flex-row lg:items-center">
					<div>
						<h1 className="text-xl font-semibold tracking-tight">{t("scheduledTask.title")}</h1>
						<p className="mt-1 text-sm text-muted-foreground">{t("scheduledTask.subtitle")}</p>
					</div>
					<AuthGuard check="scheduled-task:create">
						<Button onClick={openCreate}>
							<Icon icon="solar:add-circle-bold-duotone" size={18} />
							{t("scheduledTask.actions.create")}
						</Button>
					</AuthGuard>
				</div>
			</CardHeader>
			<CardContent className="pt-5">
				<Tabs
					value={activeTab}
					onValueChange={(value) => {
						setActiveTab(value);
						if (value === "runs") void runsQuery.refetch();
						if (value === "tasks") void tasksQuery.refetch();
					}}
				>
					<TabsList>
						<TabsTrigger value="tasks">
							<Icon icon="solar:clock-circle-bold-duotone" />
							{t("scheduledTask.tabs.tasks")}
						</TabsTrigger>
						<AuthGuard check="scheduled-task-run:view">
							<TabsTrigger value="runs">
								<Icon icon="solar:history-bold-duotone" />
								{t("scheduledTask.tabs.runs")}
							</TabsTrigger>
						</AuthGuard>
					</TabsList>

					<TabsContent value="tasks" className="mt-4 space-y-4">
						<div className="flex flex-col gap-3 sm:flex-row">
							<Input
								className="sm:w-72"
								placeholder={t("scheduledTask.filters.searchTasks")}
								value={taskKeyword}
								onChange={(event) => {
									setTaskKeyword(event.target.value);
									setTaskPage(1);
								}}
							/>
							<Select
								allowClear
								className="sm:w-40"
								placeholder={t("scheduledTask.filters.status")}
								value={taskStatus}
								onChange={(value) => {
									setTaskStatus(value);
									setTaskPage(1);
								}}
								options={[
									{ label: t("scheduledTask.status.enabled"), value: 1 },
									{ label: t("scheduledTask.status.disabled"), value: 0 },
								]}
							/>
						</div>
						<Table
							rowKey="id"
							size="small"
							loading={tasksQuery.isLoading}
							scroll={{ x: "max-content" }}
							columns={taskColumns}
							dataSource={tasksQuery.data?.list ?? []}
							pagination={{
								current: taskPage,
								pageSize: taskPageSize,
								total: tasksQuery.data?.total ?? 0,
								showSizeChanger: true,
								showTotal: (total) => t("scheduledTask.pagination.total", { total }),
								onChange: (page, pageSize) => {
									setTaskPage(page);
									setTaskPageSize(pageSize);
								},
							}}
						/>
					</TabsContent>

					<TabsContent value="runs" className="mt-4 space-y-4">
						<div className="flex flex-wrap gap-3">
							<Input
								className="w-64"
								placeholder={t("scheduledTask.filters.searchRuns")}
								value={runKeyword}
								onChange={(event) => {
									setRunKeyword(event.target.value);
									setRunPage(1);
								}}
							/>
							<Select
								allowClear
								className="w-44"
								placeholder={t("scheduledTask.filters.task")}
								value={runTaskId}
								onChange={(value) => {
									setRunTaskId(value);
									setRunPage(1);
								}}
								options={(tasksQuery.data?.list ?? []).map((task) => ({ label: task.name, value: task.id }))}
							/>
							<Select
								allowClear
								className="w-40"
								placeholder={t("scheduledTask.filters.status")}
								value={runStatus}
								onChange={(value) => {
									setRunStatus(value);
									setRunPage(1);
								}}
								options={["QUEUED", "RUNNING", "SUCCESS", "FAILED", "SKIPPED"].map((value) => ({
									label: t(`scheduledTask.runStatus.${value}`),
									value,
								}))}
							/>
							<Select
								allowClear
								className="w-40"
								placeholder={t("scheduledTask.filters.trigger")}
								value={triggerType}
								onChange={(value) => {
									setTriggerType(value);
									setRunPage(1);
								}}
								options={["SCHEDULED", "MANUAL", "RECOVERY"].map((value) => ({
									label: t(`scheduledTask.trigger.${value}`),
									value,
								}))}
							/>
							<RangePicker
								showTime
								onChange={(dates) => {
									setStartedFrom(dates?.[0]?.toISOString());
									setStartedTo(dates?.[1]?.toISOString());
									setRunPage(1);
								}}
							/>
							<AuthGuard check="scheduled-task-run:delete">
								<Popconfirm title={t("scheduledTask.confirm.cleanRuns")} onConfirm={() => cleanRunsMutation.mutate()}>
									<Button variant="outline" className="text-error">
										<Icon icon="solar:trash-bin-trash-bold-duotone" size={18} />
										{t("scheduledTask.actions.clean")}
									</Button>
								</Popconfirm>
							</AuthGuard>
						</div>
						<Table
							rowKey="id"
							size="small"
							loading={runsQuery.isLoading}
							scroll={{ x: "max-content" }}
							columns={runColumns}
							dataSource={runsQuery.data?.list ?? []}
							pagination={{
								current: runPage,
								pageSize: runPageSize,
								total: runsQuery.data?.total ?? 0,
								showSizeChanger: true,
								showTotal: (total) => t("scheduledTask.pagination.total", { total }),
								onChange: (page, pageSize) => {
									setRunPage(page);
									setRunPageSize(pageSize);
								},
							}}
						/>
					</TabsContent>
				</Tabs>
			</CardContent>

			<ScheduledTaskForm
				open={formOpen}
				task={editingTask}
				handlers={(handlersQuery.data ?? []).filter(
					(handler) => canManageCleanup || handler.key !== "audit.cleanup-logs",
				)}
				isSaving={createMutation.isPending || updateMutation.isPending}
				onOpenChange={(open) => {
					if (!open) closeForm();
				}}
				onSave={saveTask}
			/>
			<RunDetailDrawer
				run={detailRun}
				open={detailRun !== null}
				onOpenChange={(open) => {
					if (!open) setDetailRun(null);
				}}
			/>
		</Card>
	);
}
