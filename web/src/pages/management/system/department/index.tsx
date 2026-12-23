import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table, TreeSelect } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createDepartmentSchema } from "#/contracts/organization";
import { BasicStatus } from "#/enum";
import type { CreateDepartmentReq, UpdateDepartmentReq } from "@/api/services/departmentService";
import departmentService from "@/api/services/departmentService";
import { Icon } from "@/components/icon";
import { queryClient } from "@/lib/query-client";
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

type DeptFormValues = {
	parentId?: string | null;
	name: string;
	code: string;
	leader: string;
	phone: string;
	email: string;
	order: number;
	status: number;
	desc: string;
};

const DEFAULT_FORM: DeptFormValues = {
	parentId: undefined, name: "", code: "", leader: "", phone: "", email: "",
	order: 0, status: BasicStatus.ENABLE, desc: "",
};

export default function DepartmentPage() {
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const form = useForm<DeptFormValues>({ defaultValues: { ...DEFAULT_FORM }, resolver: sharedZodResolver<DeptFormValues>(createDepartmentSchema) });

	const { data: departments = [], isLoading } = useQuery({
		queryKey: ["departments"],
		queryFn: () => departmentService.tree(),
	});

	const createMutation = useMutation({
		mutationFn: (d: CreateDepartmentReq) => departmentService.create(d),
		onSuccess: () => { toast.success("Department created"); queryClient.invalidateQueries({ queryKey: ["departments"] }); closeModal(); },
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdateDepartmentReq & { id: string }) => departmentService.update(id, d),
		onSuccess: () => { toast.success("Department updated"); queryClient.invalidateQueries({ queryKey: ["departments"] }); closeModal(); },
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => departmentService.remove(id),
		onSuccess: () => { toast.success("Department deleted"); queryClient.invalidateQueries({ queryKey: ["departments"] }); },
	});

	const openCreate = (parentId?: string) => { setEditingId(null); setModalTitle("New Department"); form.reset({ ...DEFAULT_FORM, parentId: parentId || undefined }); setModalOpen(true); };
	const openEdit = (r: any) => {
		setEditingId(r.id); setModalTitle("Edit Department");
		form.reset({ parentId: r.parentId || undefined, name: r.name, code: r.code, leader: r.leader ?? "", phone: r.phone ?? "", email: r.email ?? "", order: r.order ?? 0, status: r.status ?? 0, desc: r.desc ?? "" });
		setModalOpen(true);
	};
	const closeModal = () => { setModalOpen(false); form.reset({ ...DEFAULT_FORM }); };

	const onSubmit = (values: DeptFormValues) => {
		const payload = { ...values, order: Number(values.order) };
		if (editingId) updateMutation.mutate({ id: editingId, ...payload });
		else createMutation.mutate({ ...payload, parentId: values.parentId ?? undefined });
	};

	const columns: ColumnsType<any> = [
		{ title: "Name", dataIndex: "name", width: 200 },
		{ title: "Code", dataIndex: "code", width: 150 },
		{ title: "Leader", dataIndex: "leader", width: 120 },
		{ title: "Phone", dataIndex: "phone", width: 130 },
		{ title: "Email", dataIndex: "email", width: 180, ellipsis: true },
		{ title: "Order", dataIndex: "order", width: 70, align: "center" },
		{
			title: "Status", dataIndex: "status", align: "center", width: 90,
			render: (s) => <Badge variant={s === BasicStatus.DISABLE ? "error" : "success"}>{s === BasicStatus.DISABLE ? "Disabled" : "Enabled"}</Badge>,
		},
		{
			title: "Action", key: "operation", align: "center", width: 130,
			render: (_, record) => (
				<div className="flex w-full justify-center text-gray-500">
					<Button variant="ghost" size="icon" onClick={() => openCreate(record.id)}><Icon icon="gridicons:add-outline" size={18} /></Button>
					<Button variant="ghost" size="icon" aria-label="Edit department" onClick={() => openEdit(record)}><Icon icon="solar:pen-bold-duotone" size={18} /></Button>
					<Popconfirm title="Delete this department?" onConfirm={() => deleteMutation.mutate(record.id)} okText="Yes" cancelText="No">
						<Button variant="ghost" size="icon"><Icon icon="mingcute:delete-2-fill" size={18} className="text-error!" /></Button>
					</Popconfirm>
				</div>
			),
		},
	];

	return (
		<Card>
			<CardHeader>
				<div className="flex items-center justify-between">
					<span className="text-lg font-semibold">Department Management</span>
					<Button onClick={() => openCreate()}>New</Button>
				</div>
			</CardHeader>
			<CardContent>
				<Table rowKey="id" size="small" loading={isLoading} scroll={{ x: "max-content" }} pagination={false} columns={columns} dataSource={departments} expandable={{ defaultExpandAllRows: true }} />
			</CardContent>

			<Dialog open={modalOpen} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent>
					<DialogHeader><DialogTitle>{modalTitle}</DialogTitle></DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-3 max-h-[60vh] overflow-y-auto pr-2">
							<FormField control={form.control} name="parentId" render={({ field }) => (
								<FormItem><FormLabel>Parent</FormLabel><FormControl>
									<TreeSelect
										className="w-full"
										allowClear
										treeDefaultExpandAll
										treeData={departments}
										fieldNames={{ label: "name", value: "id", children: "children" }}
										value={field.value ?? null}
										onChange={(value) => field.onChange(value ?? null)}
										placeholder="Root"
									/>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="name" render={({ field }) => (<FormItem><FormLabel>Name</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="code" render={({ field }) => (<FormItem><FormLabel>Code</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="leader" render={({ field }) => (<FormItem><FormLabel>Leader</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="phone" render={({ field }) => (<FormItem><FormLabel>Phone</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="email" render={({ field }) => (<FormItem><FormLabel>Email</FormLabel><FormControl><Input type="email" {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="order" render={({ field }) => (<FormItem><FormLabel>Order</FormLabel><FormControl><Input type="number" {...field} onChange={(e) => field.onChange(Number(e.target.value))} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.ENABLE)} id="d-s-1" /><Label htmlFor="d-s-1">Enable</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.DISABLE)} id="d-s-2" /><Label htmlFor="d-s-2">Disable</Label></div>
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
