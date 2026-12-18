import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import onlineUserService, { type OnlineUserItem } from "@/api/services/onlineUserService";
import { queryClient } from "@/lib/query-client";
import { Badge } from "@/ui/badge";
import { Button } from "@/ui/button";
import { Card, CardContent, CardHeader } from "@/ui/card";

export default function OnlineUserPage() {
	const [page, setPage] = useState(1);
	const [pageSize, setPageSize] = useState(10);
	const { data, isLoading } = useQuery({
		queryKey: ["online-users", page, pageSize],
		queryFn: () => onlineUserService.page({ page, pageSize }),
		refetchInterval: 15_000,
	});

	useEffect(() => {
		if (data && page > Math.max(1, data.totalPages)) {
			setPage(Math.max(1, data.totalPages));
		}
	}, [data, page]);

	const kickMutation = useMutation({
		mutationFn: (sessionId: string) => onlineUserService.kickout(sessionId),
		onSuccess: () => {
			toast.success("User kicked out");
			return queryClient.invalidateQueries({ queryKey: ["online-users"] });
		},
	});

	const columns: ColumnsType<OnlineUserItem> = [
		{ title: "Username", dataIndex: "username", width: 150 },
		{ title: "Email", dataIndex: "email", width: 200 },
		{ title: "IP", dataIndex: "ip", width: 140 },
		{
			title: "Login Time",
			dataIndex: "loginTime",
			width: 180,
			render: (v) => (v ? new Date(v).toLocaleString() : "-"),
		},
		{
			title: "Status",
			key: "status",
			width: 80,
			align: "center",
			render: () => <Badge variant="success">Online</Badge>,
		},
		{
			title: "Action",
			key: "operation",
			align: "center",
			width: 100,
			render: (_, record) => (
				<Popconfirm
					title="Force this user offline?"
					onConfirm={() => kickMutation.mutate(record.sessionId)}
					okText="Yes"
					cancelText="No"
				>
					<Button variant="destructive" size="sm">
						Kick Out
					</Button>
				</Popconfirm>
			),
		},
	];

	return (
		<Card>
			<CardHeader>
				<div className="flex items-center justify-between">
					<span className="text-lg font-semibold">Online Users</span>
					<Badge variant="info">{data?.total ?? 0} online</Badge>
				</div>
			</CardHeader>
			<CardContent>
				<Table
					rowKey="sessionId"
					size="small"
					loading={isLoading}
					scroll={{ x: "max-content" }}
					pagination={{
						current: page,
						pageSize,
						total: data?.total ?? 0,
						showSizeChanger: true,
						showTotal: (total) => `Total ${total}`,
						onChange: (nextPage, nextPageSize) => {
							if (nextPageSize !== pageSize) {
								setPageSize(nextPageSize);
								setPage(1);
							} else setPage(nextPage);
						},
					}}
					columns={columns}
					dataSource={data?.list ?? []}
				/>
			</CardContent>
		</Card>
	);
}
