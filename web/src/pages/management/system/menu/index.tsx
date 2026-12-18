import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table, TreeSelect } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createMenuSchema } from "#/contracts/access";
import { BasicStatus } from "#/enum";
import type { CreateMenuReq, UpdateMenuReq } from "@/api/services/menuService";
import menuService from "@/api/services/menuService";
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
import { sharedZodResolver } from "@/utils/shared-zod-resolver";

const MENU_TYPE_MAP: Record<number, string> = { 0: "GROUP", 1: "CATALOGUE", 2: "MENU" };

const getDialogPopupContainer = (triggerNode: HTMLElement) =>
	triggerNode.closest<HTMLElement>('[data-slot="dialog-content"]') ?? document.body;

type MenuFormValues = {
	parentId?: string;
	name: string;
	code: string;
	type: number;
	path: string;
	icon: string;
	component: string;
	order: number;
	status: number;
	hidden: boolean;
	disabled: boolean;
	keepAlive: boolean;
	affix: boolean;
};

const DEFAULT_FORM: MenuFormValues = {
	parentId: undefined, name: "", code: "", type: 2, path: "", icon: "", component: "",
	order: 0, status: BasicStatus.ENABLE, hidden: false, disabled: false, keepAlive: false, affix: false,
};

export default function MenuPage() {
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const form = useForm<MenuFormValues>({ defaultValues: { ...DEFAULT_FORM }, resolver: sharedZodResolver<MenuFormValues>(createMenuSchema) });

	const { data: menus = [], isLoading } = useQuery({
		queryKey: ["menus-all"],
		queryFn: () => menuService.treeAll(),
	});

	const createMutation = useMutation({
		mutationFn: (d: CreateMenuReq) => menuService.create(d),
		onSuccess: () => { toast.success("Menu created"); queryClient.invalidateQueries({ queryKey: ["menus-all"] }); closeModal(); },
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdateMenuReq & { id: string }) => menuService.update(id, d),
		onSuccess: () => { toast.success("Menu updated"); queryClient.invalidateQueries({ queryKey: ["menus-all"] }); closeModal(); },
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => menuService.remove(id),
		onSuccess: () => { toast.success("Menu deleted"); queryClient.invalidateQueries({ queryKey: ["menus-all"] }); },
	});

	const openCreate = (parentId?: string) => {
		setEditingId(null);
		setModalTitle("New Menu");
		form.reset({ ...DEFAULT_FORM, parentId: parentId || undefined });
		setModalOpen(true);
	};

	const openEdit = (r: any) => {
		setEditingId(r.id);
		setModalTitle("Edit Menu");
		form.reset({
			parentId: r.parentId || undefined, name: r.name, code: r.code, type: r.type ?? 2,
			path: r.path ?? "", icon: r.icon ?? "", component: r.component ?? "",
			order: r.order ?? 0, status: r.status ?? 0, hidden: r.hidden ?? false,
			disabled: r.disabled ?? false, keepAlive: r.keepAlive ?? false, affix: r.affix ?? false,
		});
		setModalOpen(true);
	};

	const closeModal = () => { setModalOpen(false); form.reset({ ...DEFAULT_FORM }); };

	const onSubmit = (values: MenuFormValues) => {
		const payload = { ...values, order: Number(values.order), type: Number(values.type), parentId: values.parentId || undefined };
		if (editingId) updateMutation.mutate({ id: editingId, ...payload });
		else createMutation.mutate(payload);
	};

	const columns: ColumnsType<any> = [
		{ title: "Name", dataIndex: "name", width: 200 },
		{
			title: "Type", dataIndex: "type", width: 100, align: "center",
			render: (t) => <Badge variant="info">{MENU_TYPE_MAP[t] ?? t}</Badge>,
		},
		{ title: "Path", dataIndex: "path", width: 180, ellipsis: true },
		{
			title: "Icon", dataIndex: "icon", width: 60, align: "center",
			render: (icon) => icon ? <Icon icon={icon} size={18} /> : "-",
		},
		{ title: "Component", dataIndex: "component", width: 220, ellipsis: true },
		{ title: "Order", dataIndex: "order", width: 70, align: "center" },
		{
			title: "Status", dataIndex: "status", align: "center", width: 90,
			render: (s) => <Badge variant={s === BasicStatus.DISABLE ? "error" : "success"}>{s === BasicStatus.DISABLE ? "Disabled" : "Enabled"}</Badge>,
		},
		{
			title: "Action", key: "operation", align: "center", width: 130,
			render: (_, record) => (
				<div className="flex w-full justify-center text-gray-500">
					{record.type !== 2 && (
						<Button variant="ghost" size="icon" onClick={() => openCreate(record.id)}>
							<Icon icon="gridicons:add-outline" size={18} />
						</Button>
					)}
					<Button variant="ghost" size="icon" onClick={() => openEdit(record)}>
						<Icon icon="solar:pen-bold-duotone" size={18} />
					</Button>
					<Popconfirm title="Delete this menu?" onConfirm={() => deleteMutation.mutate(record.id)} okText="Yes" cancelText="No">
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
					<span className="text-lg font-semibold">Menu Management</span>
					<Button onClick={() => openCreate()}>New</Button>
				</div>
			</CardHeader>
			<CardContent>
				<Table
					rowKey="id" size="small" loading={isLoading} scroll={{ x: "max-content" }}
					pagination={false} columns={columns} dataSource={menus}
					expandable={{ defaultExpandAllRows: true }}
				/>
			</CardContent>

			<Dialog open={modalOpen} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent className="max-w-lg">
					<DialogHeader><DialogTitle>{modalTitle}</DialogTitle></DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-3 max-h-[60vh] overflow-y-auto pr-2">
							<FormField control={form.control} name="type" render={({ field }) => (
								<FormItem><FormLabel>Type</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value="0" id="m-t-0" /><Label htmlFor="m-t-0">GROUP</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value="1" id="m-t-1" /><Label htmlFor="m-t-1">CATALOGUE</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value="2" id="m-t-2" /><Label htmlFor="m-t-2">MENU</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="parentId" render={({ field }) => (
								<FormItem><FormLabel>Parent</FormLabel><FormControl>
									<TreeSelect
										className="w-full" allowClear treeDefaultExpandAll
										getPopupContainer={getDialogPopupContainer}
										treeData={menus} fieldNames={{ label: "name", value: "id", children: "children" }}
										value={field.value} onChange={field.onChange} placeholder="Root"
									/>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="name" render={({ field }) => (<FormItem><FormLabel>Name</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="code" render={({ field }) => (<FormItem><FormLabel>Code</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="path" render={({ field }) => (<FormItem><FormLabel>Path</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="icon" render={({ field }) => (<FormItem><FormLabel>Icon</FormLabel><FormControl><Input {...field} placeholder="e.g. ic-dashboard" /></FormControl></FormItem>)} />
							<FormField control={form.control} name="component" render={({ field }) => (<FormItem><FormLabel>Component</FormLabel><FormControl><Input {...field} placeholder="/pages/..." /></FormControl></FormItem>)} />
							<FormField control={form.control} name="order" render={({ field }) => (<FormItem><FormLabel>Order</FormLabel><FormControl><Input type="number" {...field} onChange={(e) => field.onChange(Number(e.target.value))} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.ENABLE)} id="m-s-1" /><Label htmlFor="m-s-1">Enable</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.DISABLE)} id="m-s-2" /><Label htmlFor="m-s-2">Disable</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="hidden" render={({ field }) => (
								<FormItem><FormLabel>Hidden</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(v === "true")} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value="false" id="m-h-1" /><Label htmlFor="m-h-1">Show</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value="true" id="m-h-2" /><Label htmlFor="m-h-2">Hide</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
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
