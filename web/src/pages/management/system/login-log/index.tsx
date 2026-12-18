import loginLogService from "@/api/services/loginLogService";
import type { LoginLogItem } from "@/api/services/loginLogService";
import { queryClient } from "@/lib/query-client";
import { useUserPermissions } from "@/store/userStore";
import { Badge } from "@/ui/badge";
import { Button } from "@/ui/button";
import { Card, CardContent, CardHeader } from "@/ui/card";
import { Input } from "@/ui/input";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Table, Popconfirm } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { toast } from "sonner";

export default function LoginLogPage() {
	const [page, setPage] = useState(1);
	const [pageSize, setPageSize] = useState(10);
	const [keyword, setKeyword] = useState("");
	const permissions = useUserPermissions();
	const canClean = permissions.some((permission) => permission.code === "login-log:delete");

	const { data, isLoading } = useQuery({
		queryKey: ["login-logs", page, pageSize, keyword],
		queryFn: () => loginLogService.list({ page, pageSize, keyword: keyword || undefined }),
	});

	const cleanMutation = useMutation({
		mutationFn: () => loginLogService.clean(),
		onSuccess: (result) => {
			toast.success(
				`Deleted ${result.deletedCount} login logs older than ${result.retentionDays} days. ${result.hasMore ? "More expired logs remain." : "No more expired logs remain."}`,
			);
			queryClient.invalidateQueries({ queryKey: ["login-logs"] });
		},
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => loginLogService.remove(id),
		onSuccess: () => {
			toast.success("Log deleted");
			queryClient.invalidateQueries({ queryKey: ["login-logs"] });
		},
	});

	const columns: ColumnsType<LoginLogItem> = [
		{ title: "Username", dataIndex: "username", width: 130 },
		{ title: "IP", dataIndex: "ip", width: 130 },
		{ title: "Browser", dataIndex: "browser", width: 120 },
		{ title: "OS", dataIndex: "os", width: 120 },
		{ title: "Location", dataIndex: "location", width: 130, ellipsis: true },
		{
			title: "Status",
			dataIndex: "status",
			width: 80,
			align: "center",
			render: (s) => <Badge variant={s === 1 ? "success" : "error"}>{s === 1 ? "OK" : "Fail"}</Badge>,
		},
		{ title: "Message", dataIndex: "message", width: 160, ellipsis: true },
		{
			title: "Time",
			dataIndex: "createdAt",
			width: 170,
			render: (v) => (v ? new Date(v).toLocaleString() : "-"),
		},
		{
			title: "Action",
			key: "operation",
			align: "center",
			width: 60,
			render: (_, record) =>
				record.allowedActions.includes("delete") ? (
					<Popconfirm
						title="Delete this log?"
						onConfirm={() => deleteMutation.mutate(record.id)}
						okText="Yes"
						cancelText="No"
					>
						<Button variant="ghost" size="sm" className="text-error">
							Del
						</Button>
					</Popconfirm>
				) : null,
		},
	];

	return (
		<Card>
			<CardHeader>
				<div className="flex items-center justify-between">
					<div className="flex items-center gap-2">
						<span className="text-lg font-semibold">Login Logs</span>
						<Input
							placeholder="Search..."
							className="ml-4 w-60"
							value={keyword}
							onChange={(e) => {
								setKeyword(e.target.value);
								setPage(1);
							}}
						/>
					</div>
					{canClean && (
						<Popconfirm
							title="Delete login logs older than 180 days?"
							onConfirm={() => cleanMutation.mutate()}
							okText="Yes"
							cancelText="No"
						>
							<Button variant="destructive" size="sm">
								Clean Expired
							</Button>
						</Popconfirm>
					)}
				</div>
			</CardHeader>
			<CardContent>
				<Table
					rowKey="id"
					size="small"
					loading={isLoading}
					scroll={{ x: "max-content" }}
					columns={columns}
					dataSource={data?.list ?? []}
					pagination={{
						current: page,
						pageSize,
						total: data?.total ?? 0,
						showSizeChanger: true,
						showTotal: (total) => `Total ${total}`,
						onChange: (p, ps) => {
							setPage(p);
							setPageSize(ps);
						},
					}}
				/>
			</CardContent>
		</Card>
	);
}
