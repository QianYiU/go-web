import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createSysConfigSchema, type SysConfigType } from "#/contracts/settings";
import type { CreateSysConfigReq, SysConfigItem, UpdateSysConfigReq } from "@/api/services/sysConfigService";
import sysConfigService from "@/api/services/sysConfigService";
import { AuthGuard } from "@/components/auth/auth-guard";
import { useAuthCheck } from "@/components/auth/use-auth";
import { Icon } from "@/components/icon";
import { queryClient } from "@/lib/query-client";
import { Badge } from "@/ui/badge";
import { Button } from "@/ui/button";
import { Card, CardContent, CardHeader } from "@/ui/card";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/ui/dialog";
import { Form, FormControl, FormField, FormItem, FormLabel } from "@/ui/form";
import { Input } from "@/ui/input";
import { Textarea } from "@/ui/textarea";
import { sharedZodResolver } from "@/utils/shared-zod-resolver";

type ConfigFormValues = {
	name: string;
	key: string;
	value: string;
	type: SysConfigType;
	desc: string;
};

const DEFAULT_FORM: ConfigFormValues = {
	name: "",
	key: "",
	value: "",
	type: "string",
	desc: "",
};

export default function SysConfigPage() {
	const canEdit = useAuthCheck().check("config:update");
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const [isBuiltIn, setIsBuiltIn] = useState(false);
	const form = useForm<ConfigFormValues>({
		defaultValues: { ...DEFAULT_FORM },
		resolver: sharedZodResolver<ConfigFormValues>(createSysConfigSchema),
	});

	const { data: configs = [], isLoading } = useQuery({
		queryKey: ["sys-configs"],
		queryFn: () => sysConfigService.list(),
	});

	const createMutation = useMutation({
		mutationFn: (d: CreateSysConfigReq) => sysConfigService.create(d),
		onSuccess: () => {
			toast.success("Config created");
			queryClient.invalidateQueries({ queryKey: ["sys-configs"] });
			closeModal();
		},
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdateSysConfigReq & { id: string }) => sysConfigService.update(id, d),
		onSuccess: () => {
			toast.success("Config updated");
			queryClient.invalidateQueries({ queryKey: ["sys-configs"] });
			closeModal();
		},
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => sysConfigService.remove(id),
		onSuccess: () => {
			toast.success("Config deleted");
			queryClient.invalidateQueries({ queryKey: ["sys-configs"] });
		},
	});

	const openCreate = () => {
		setEditingId(null);
		setIsBuiltIn(false);
		setModalTitle("New Config");
		form.reset({ ...DEFAULT_FORM });
		setModalOpen(true);
	};
	const openEdit = (r: SysConfigItem) => {
		if (r.readOnly) return;
		setEditingId(r.id);
		setIsBuiltIn(r.isBuiltIn ?? false);
		setModalTitle("Edit Config");
		form.reset({
			name: r.name,
			key: r.key,
			value: r.value ?? "",
			type: r.type ?? "string",
			desc: r.desc ?? "",
		});
		setModalOpen(true);
	};
	const closeModal = () => {
		setModalOpen(false);
		form.reset({ ...DEFAULT_FORM });
	};

	const onSubmit = (values: ConfigFormValues) => {
		if (editingId) updateMutation.mutate({ id: editingId, ...values });
		else createMutation.mutate(values);
	};

	const columns: ColumnsType<SysConfigItem> = [
		{ title: "Name", dataIndex: "name", width: 180 },
		{ title: "Key", dataIndex: "key", width: 200 },
		{ title: "Value", dataIndex: "value", width: 200, ellipsis: true },
		{ title: "Type", dataIndex: "type", width: 100, align: "center" },
		{
			title: "Built-in",
			dataIndex: "isBuiltIn",
			width: 90,
			align: "center",
			render: (v: boolean) => <Badge variant={v ? "info" : "secondary"}>{v ? "Yes" : "No"}</Badge>,
		},
		{
			title: "Availability",
			dataIndex: "readOnly",
			width: 120,
			render: (_: boolean, record) =>
				record.readOnly ? (
					<span title={record.readOnlyReason ?? ""}>
						<Badge variant="secondary">Not active</Badge>
					</span>
				) : (
					<Badge variant="info">Editable</Badge>
				),
		},
		{
			title: "Description",
			dataIndex: "desc",
			ellipsis: true,
			render: (value: string | null, record) =>
				record.readOnlyReason ? (
					<span title={record.readOnlyReason}>
						{record.readOnlyReason}
						{value ? ` ${value}` : ""}
					</span>
				) : (
					value
				),
		},
		{
			title: "Action",
			key: "operation",
			align: "center",
			width: 100,
			render: (_, record) => (
				<AuthGuard check="config:update">
					<div className="flex w-full justify-center text-gray-500">
						{!record.readOnly && (
							<Button variant="ghost" size="icon" onClick={() => openEdit(record)} aria-label={`Edit ${record.key}`}>
								<Icon icon="solar:pen-bold-duotone" size={18} />
							</Button>
						)}
						{!record.isBuiltIn && !record.readOnly && (
							<Popconfirm
								title="Delete this config?"
								onConfirm={() => deleteMutation.mutate(record.id)}
								okText="Yes"
								cancelText="No"
							>
								<Button variant="ghost" size="icon">
									<Icon icon="mingcute:delete-2-fill" size={18} className="text-error!" />
								</Button>
							</Popconfirm>
						)}
					</div>
				</AuthGuard>
			),
		},
	];

	return (
		<Card>
			<CardHeader>
				<div className="flex items-center justify-between">
					<span className="text-lg font-semibold">System Configuration</span>
					<AuthGuard check="config:update">
						<Button onClick={openCreate}>New</Button>
					</AuthGuard>
				</div>
			</CardHeader>
			<CardContent>
				<Table
					rowKey="id"
					size="small"
					loading={isLoading}
					scroll={{ x: "max-content" }}
					pagination={false}
					columns={columns}
					dataSource={configs}
				/>
			</CardContent>

			<Dialog open={modalOpen && canEdit} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent>
					<DialogHeader>
						<DialogTitle>{modalTitle}</DialogTitle>
					</DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
							<FormField
								control={form.control}
								name="name"
								render={({ field }) => (
									<FormItem>
										<FormLabel>Name</FormLabel>
										<FormControl>
											<Input {...field} />
										</FormControl>
									</FormItem>
								)}
							/>
							<FormField
								control={form.control}
								name="key"
								render={({ field }) => (
									<FormItem>
										<FormLabel>Key</FormLabel>
										<FormControl>
											<Input {...field} disabled={isBuiltIn} />
										</FormControl>
									</FormItem>
								)}
							/>
							<FormField
								control={form.control}
								name="value"
								render={({ field }) => (
									<FormItem>
										<FormLabel>Value</FormLabel>
										<FormControl>
											<Input {...field} />
										</FormControl>
									</FormItem>
								)}
							/>
							<FormField
								control={form.control}
								name="type"
								render={({ field }) => (
									<FormItem>
										<FormLabel>Type</FormLabel>
										<FormControl>
											<Input {...field} disabled={isBuiltIn} placeholder="string / number / boolean / json" />
										</FormControl>
									</FormItem>
								)}
							/>
							<FormField
								control={form.control}
								name="desc"
								render={({ field }) => (
									<FormItem>
										<FormLabel>Description</FormLabel>
										<FormControl>
											<Textarea {...field} />
										</FormControl>
									</FormItem>
								)}
							/>
							<DialogFooter>
								<Button variant="outline" type="button" onClick={closeModal}>
									Cancel
								</Button>
								<Button type="submit" disabled={createMutation.isPending || updateMutation.isPending}>
									Save
								</Button>
							</DialogFooter>
						</form>
					</Form>
				</DialogContent>
			</Dialog>
		</Card>
	);
}
