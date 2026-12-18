import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createPermissionSchema } from "#/contracts/access";
import { BasicStatus } from "#/enum";
import type { CreatePermissionReq, UpdatePermissionReq } from "@/api/services/permissionService";
import permissionService from "@/api/services/permissionService";
import { Icon } from "@/components/icon";
import { queryClient } from "@/lib/query-client";
import { useUserInfo } from "@/store/userStore";
import { Badge } from "@/ui/badge";
import { Button } from "@/ui/button";
import { Card, CardContent, CardHeader } from "@/ui/card";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/ui/dialog";
import { Form, FormControl, FormField, FormItem, FormLabel } from "@/ui/form";
import { Input } from "@/ui/input";
import { Label } from "@/ui/label";
import { RadioGroup, RadioGroupItem } from "@/ui/radio-group";
import { Textarea } from "@/ui/textarea";
import { sharedZodResolver } from "@/utils/shared-zod-resolver";

type PermFormValues = {
	name: string;
	code: string;
	type: number;
	order: number;
	status: number;
	desc: string;
};

const DEFAULT_FORM: PermFormValues = { name: "", code: "", type: 1, order: 0, status: BasicStatus.ENABLE, desc: "" };

export default function PermissionPage() {
	const userInfo = useUserInfo();
	const isSuperAdmin = userInfo.roles?.some((role) => role.code === "super_admin" || (role as typeof role & { systemKey?: string | null }).systemKey === "super_admin") ?? false;
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const form = useForm<PermFormValues>({ defaultValues: { ...DEFAULT_FORM }, resolver: sharedZodResolver<PermFormValues>(createPermissionSchema) });

	const { data: permissions = [], isLoading } = useQuery({
		queryKey: ["permissions"],
		queryFn: () => permissionService.list(),
	});

	const createMutation = useMutation({
		mutationFn: (d: CreatePermissionReq) => permissionService.create(d),
		onSuccess: () => { toast.success("Permission created"); queryClient.invalidateQueries({ queryKey: ["permissions"] }); closeModal(); },
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdatePermissionReq & { id: string }) => permissionService.update(id, d),
		onSuccess: () => { toast.success("Permission updated"); queryClient.invalidateQueries({ queryKey: ["permissions"] }); closeModal(); },
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => permissionService.remove(id),
		onSuccess: () => { toast.success("Permission deleted"); queryClient.invalidateQueries({ queryKey: ["permissions"] }); },
	});

	const openCreate = () => { setEditingId(null); setModalTitle("New Permission"); form.reset({ ...DEFAULT_FORM }); setModalOpen(true); };
	const openEdit = (r: any) => { setEditingId(r.id); setModalTitle("Edit Permission"); form.reset({ name: r.name, code: r.code, type: r.type ?? 1, order: r.order ?? 0, status: r.status ?? 0, desc: r.desc ?? "" }); setModalOpen(true); };
	const closeModal = () => { setModalOpen(false); form.reset({ ...DEFAULT_FORM }); };

	const onSubmit = (values: PermFormValues) => {
		const payload = { ...values, order: Number(values.order), type: Number(values.type) };
		if (editingId) updateMutation.mutate({ id: editingId, ...payload });
		else createMutation.mutate(payload);
	};

	const columns: ColumnsType<any> = [
		{ title: "Name", dataIndex: "name", width: 200 },
		{ title: "Code", dataIndex: "code", width: 200 },
		{
			title: "Type", dataIndex: "type", width: 100, align: "center",
			render: (t) => <Badge variant="info">{t === 1 ? "Menu" : t === 2 ? "Button" : "API"}</Badge>,
		},
		{ title: "Order", dataIndex: "order", width: 80, align: "center" },
		{
			title: "Status", dataIndex: "status", align: "center", width: 100,
			render: (s) => <Badge variant={s === BasicStatus.DISABLE ? "error" : "success"}>{s === BasicStatus.DISABLE ? "Disabled" : "Enabled"}</Badge>,
		},
		{ title: "Description", dataIndex: "desc", ellipsis: true },
		{
			title: "Action", key: "operation", align: "center", width: 100,
			render: (_, record) => (
				<div className="flex w-full justify-center text-gray-500">
					{isSuperAdmin && <Button variant="ghost" size="icon" onClick={() => openEdit(record)} aria-label="Edit permission"><Icon icon="solar:pen-bold-duotone" size={18} /></Button>}
					{isSuperAdmin && <Popconfirm title="Delete this permission?" onConfirm={() => deleteMutation.mutate(record.id)} okText="Yes" cancelText="No">
						<Button variant="ghost" size="icon"><Icon icon="mingcute:delete-2-fill" size={18} className="text-error!" /></Button>
					</Popconfirm>}
				</div>
			),
		},
	];

	return (
		<Card>
			<CardHeader>
				<div className="flex items-center justify-between">
					<span className="text-lg font-semibold">Permission List</span>
					{isSuperAdmin && <Button onClick={openCreate}>New</Button>}
				</div>
			</CardHeader>
			<CardContent>
				<Table rowKey="id" size="small" loading={isLoading} scroll={{ x: "max-content" }} pagination={false} columns={columns} dataSource={permissions} />
			</CardContent>

			<Dialog open={modalOpen} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent>
					<DialogHeader><DialogTitle>{modalTitle}</DialogTitle></DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
							<FormField control={form.control} name="name" render={({ field }) => (<FormItem><FormLabel>Name</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="code" render={({ field }) => (<FormItem><FormLabel>Code</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="type" render={({ field }) => (
								<FormItem><FormLabel>Type</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value="1" id="p-t-1" /><Label htmlFor="p-t-1">Menu</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value="2" id="p-t-2" /><Label htmlFor="p-t-2">Button</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value="3" id="p-t-3" /><Label htmlFor="p-t-3">API</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="order" render={({ field }) => (<FormItem><FormLabel>Order</FormLabel><FormControl><Input type="number" {...field} onChange={(e) => field.onChange(Number(e.target.value))} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.ENABLE)} id="p-s-1" /><Label htmlFor="p-s-1">Enable</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.DISABLE)} id="p-s-2" /><Label htmlFor="p-s-2">Disable</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="desc" render={({ field }) => (<FormItem><FormLabel>Description</FormLabel><FormControl><Textarea {...field} /></FormControl></FormItem>)} />
							<DialogFooter>
								<Button variant="outline" type="button" onClick={closeModal}>Cancel</Button>
								<Button type="submit" disabled={createMutation.isPending || updateMutation.isPending}>Save</Button>
							</DialogFooter>
						</form>
					</Form>
				</DialogContent>
			</Dialog>
		</Card>
	);
}
