import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createPositionSchema } from "#/contracts/organization";
import { BasicStatus } from "#/enum";
import type { CreatePositionReq, UpdatePositionReq } from "@/api/services/positionService";
import positionService from "@/api/services/positionService";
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

type PosFormValues = {
	name: string;
	code: string;
	order: number;
	status: number;
	desc: string;
};

const DEFAULT_FORM: PosFormValues = { name: "", code: "", order: 0, status: BasicStatus.ENABLE, desc: "" };

export default function PositionPage() {
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const form = useForm<PosFormValues>({ defaultValues: { ...DEFAULT_FORM }, resolver: sharedZodResolver<PosFormValues>(createPositionSchema) });

	const { data: positions = [], isLoading } = useQuery({
		queryKey: ["positions"],
		queryFn: () => positionService.list(),
	});

	const createMutation = useMutation({
		mutationFn: (d: CreatePositionReq) => positionService.create(d),
		onSuccess: () => { toast.success("Position created"); queryClient.invalidateQueries({ queryKey: ["positions"] }); closeModal(); },
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdatePositionReq & { id: string }) => positionService.update(id, d),
		onSuccess: () => { toast.success("Position updated"); queryClient.invalidateQueries({ queryKey: ["positions"] }); closeModal(); },
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => positionService.remove(id),
		onSuccess: () => { toast.success("Position deleted"); queryClient.invalidateQueries({ queryKey: ["positions"] }); },
	});

	const openCreate = () => { setEditingId(null); setModalTitle("New Position"); form.reset({ ...DEFAULT_FORM }); setModalOpen(true); };
	const openEdit = (r: any) => { setEditingId(r.id); setModalTitle("Edit Position"); form.reset({ name: r.name, code: r.code, order: r.order ?? 0, status: r.status ?? 0, desc: r.desc ?? "" }); setModalOpen(true); };
	const closeModal = () => { setModalOpen(false); form.reset({ ...DEFAULT_FORM }); };

	const onSubmit = (values: PosFormValues) => {
		const payload = { ...values, order: Number(values.order) };
		if (editingId) updateMutation.mutate({ id: editingId, ...payload });
		else createMutation.mutate(payload);
	};

	const columns: ColumnsType<any> = [
		{ title: "Name", dataIndex: "name", width: 200 },
		{ title: "Code", dataIndex: "code", width: 200 },
		{ title: "Order", dataIndex: "order", width: 80, align: "center" },
		{
			title: "Status", dataIndex: "status", align: "center", width: 100,
			render: (s) => <Badge variant={s === BasicStatus.DISABLE ? "error" : "success"}>{s === BasicStatus.DISABLE ? "Disabled" : "Enabled"}</Badge>,
		},
		{ title: "Description", dataIndex: "desc", ellipsis: true },
		{
			title: "Created", dataIndex: "createdAt", width: 170,
			render: (v) => v ? new Date(v).toLocaleString() : "-",
		},
		{
			title: "Action", key: "operation", align: "center", width: 100,
			render: (_, record) => (
				<div className="flex w-full justify-center text-gray-500">
					<Button variant="ghost" size="icon" onClick={() => openEdit(record)}><Icon icon="solar:pen-bold-duotone" size={18} /></Button>
					<Popconfirm title="Delete this position?" onConfirm={() => deleteMutation.mutate(record.id)} okText="Yes" cancelText="No">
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
					<span className="text-lg font-semibold">Position Management</span>
					<Button onClick={openCreate}>New</Button>
				</div>
			</CardHeader>
			<CardContent>
				<Table rowKey="id" size="small" loading={isLoading} scroll={{ x: "max-content" }} pagination={false} columns={columns} dataSource={positions} />
			</CardContent>

			<Dialog open={modalOpen} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent>
					<DialogHeader><DialogTitle>{modalTitle}</DialogTitle></DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
							<FormField control={form.control} name="name" render={({ field }) => (<FormItem><FormLabel>Name</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="code" render={({ field }) => (<FormItem><FormLabel>Code</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="order" render={({ field }) => (<FormItem><FormLabel>Order</FormLabel><FormControl><Input type="number" {...field} onChange={(e) => field.onChange(Number(e.target.value))} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.ENABLE)} id="pos-s-1" /><Label htmlFor="pos-s-1">Enable</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.DISABLE)} id="pos-s-2" /><Label htmlFor="pos-s-2">Disable</Label></div>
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
