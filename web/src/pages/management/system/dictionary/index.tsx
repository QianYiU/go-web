import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createDictItemSchema, createDictTypeSchema } from "#/contracts/settings";
import { BasicStatus } from "#/enum";
import type { CreateDictDataReq, CreateDictTypeReq, DictTypeItem, UpdateDictDataReq, UpdateDictTypeReq } from "@/api/services/dictionaryService";
import dictionaryService from "@/api/services/dictionaryService";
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

type TypeFormValues = { name: string; code: string; status: number; desc: string };
type DataFormValues = { label: string; value: string; order: number; status: number; cssClass: string; tagType: string; desc: string };

const DEFAULT_TYPE: TypeFormValues = { name: "", code: "", status: BasicStatus.ENABLE, desc: "" };
const DEFAULT_DATA: DataFormValues = { label: "", value: "", order: 0, status: BasicStatus.ENABLE, cssClass: "", tagType: "", desc: "" };

export default function DictionaryPage() {
	const [selectedType, setSelectedType] = useState<DictTypeItem | null>(null);

	const [typeModal, setTypeModal] = useState(false);
	const [typeTitle, setTypeTitle] = useState("New");
	const [editTypeId, setEditTypeId] = useState<string | null>(null);
	const typeForm = useForm<TypeFormValues>({ defaultValues: { ...DEFAULT_TYPE }, resolver: sharedZodResolver<TypeFormValues>(createDictTypeSchema) });

	const [dataModal, setDataModal] = useState(false);
	const [dataTitle, setDataTitle] = useState("New");
	const [editDataId, setEditDataId] = useState<string | null>(null);
	const dataForm = useForm<DataFormValues>({
		defaultValues: { ...DEFAULT_DATA },
		resolver: sharedZodResolver<DataFormValues>(createDictItemSchema.omit({ dictTypeId: true })),
	});

	const { data: types = [], isLoading: typesLoading } = useQuery({
		queryKey: ["dict-types"],
		queryFn: () => dictionaryService.listTypes(),
	});

	const { data: items = [], isLoading: itemsLoading } = useQuery({
		queryKey: ["dict-items", selectedType?.id],
		queryFn: () => selectedType ? dictionaryService.listItems(selectedType.id) : Promise.resolve([]),
		enabled: !!selectedType,
	});

	const createTypeMut = useMutation({
		mutationFn: (d: CreateDictTypeReq) => dictionaryService.createType(d),
		onSuccess: () => { toast.success("Type created"); queryClient.invalidateQueries({ queryKey: ["dict-types"] }); setTypeModal(false); },
	});
	const updateTypeMut = useMutation({
		mutationFn: ({ id, ...d }: UpdateDictTypeReq & { id: string }) => dictionaryService.updateType(id, d),
		onSuccess: () => { toast.success("Type updated"); queryClient.invalidateQueries({ queryKey: ["dict-types"] }); setTypeModal(false); },
	});
	const deleteTypeMut = useMutation({
		mutationFn: (id: string) => dictionaryService.removeType(id),
		onSuccess: () => {
			toast.success("Type deleted");
			queryClient.invalidateQueries({ queryKey: ["dict-types"] });
			if (selectedType?.id === deleteTypeMut.variables) setSelectedType(null);
		},
	});

	const createDataMut = useMutation({
		mutationFn: (d: CreateDictDataReq) => dictionaryService.createItem(d),
		onSuccess: () => { toast.success("Item created"); queryClient.invalidateQueries({ queryKey: ["dict-items"] }); setDataModal(false); },
	});
	const updateDataMut = useMutation({
		mutationFn: ({ id, ...d }: UpdateDictDataReq & { id: string }) => dictionaryService.updateItem(id, d),
		onSuccess: () => { toast.success("Item updated"); queryClient.invalidateQueries({ queryKey: ["dict-items"] }); setDataModal(false); },
	});
	const deleteDataMut = useMutation({
		mutationFn: (id: string) => dictionaryService.removeItem(id),
		onSuccess: () => { toast.success("Item deleted"); queryClient.invalidateQueries({ queryKey: ["dict-items"] }); },
	});

	const typeColumns: ColumnsType<any> = [
		{ title: "Name", dataIndex: "name", width: 140 },
		{ title: "Code", dataIndex: "code", width: 140 },
		{
			title: "Status", dataIndex: "status", width: 80, align: "center",
			render: (s) => <Badge variant={s === BasicStatus.DISABLE ? "error" : "success"}>{s === BasicStatus.DISABLE ? "Off" : "On"}</Badge>,
		},
		{
			title: "Action", key: "op", width: 100, align: "center",
			render: (_, record) => (
				<div className="flex justify-center text-gray-500">
					<Button variant="ghost" size="icon" onClick={() => { setEditTypeId(record.id); setTypeTitle("Edit Type"); typeForm.reset({ name: record.name, code: record.code, status: record.status ?? 0, desc: record.desc ?? "" }); setTypeModal(true); }}>
						<Icon icon="solar:pen-bold-duotone" size={16} />
					</Button>
					<Popconfirm title="Delete?" onConfirm={() => deleteTypeMut.mutate(record.id)} okText="Yes" cancelText="No">
						<Button variant="ghost" size="icon"><Icon icon="mingcute:delete-2-fill" size={16} className="text-error!" /></Button>
					</Popconfirm>
				</div>
			),
		},
	];

	const dataColumns: ColumnsType<any> = [
		{ title: "Label", dataIndex: "label", width: 140 },
		{ title: "Value", dataIndex: "value", width: 120 },
		{ title: "Order", dataIndex: "order", width: 70, align: "center" },
		{
			title: "Status", dataIndex: "status", width: 80, align: "center",
			render: (s) => <Badge variant={s === BasicStatus.DISABLE ? "error" : "success"}>{s === BasicStatus.DISABLE ? "Off" : "On"}</Badge>,
		},
		{ title: "Description", dataIndex: "desc", ellipsis: true },
		{
			title: "Action", key: "op", width: 100, align: "center",
			render: (_, record) => (
				<div className="flex justify-center text-gray-500">
					<Button variant="ghost" size="icon" onClick={() => { setEditDataId(record.id); setDataTitle("Edit Item"); dataForm.reset({ label: record.label, value: record.value, order: record.order ?? 0, status: record.status ?? 0, cssClass: record.cssClass ?? "", tagType: record.tagType ?? "", desc: record.desc ?? "" }); setDataModal(true); }}>
						<Icon icon="solar:pen-bold-duotone" size={16} />
					</Button>
					<Popconfirm title="Delete?" onConfirm={() => deleteDataMut.mutate(record.id)} okText="Yes" cancelText="No">
						<Button variant="ghost" size="icon"><Icon icon="mingcute:delete-2-fill" size={16} className="text-error!" /></Button>
					</Popconfirm>
				</div>
			),
		},
	];

	const onTypeSubmit = (values: TypeFormValues) => {
		if (editTypeId) updateTypeMut.mutate({ id: editTypeId, ...values });
		else createTypeMut.mutate(values);
	};

	const onDataSubmit = (values: DataFormValues) => {
		if (!selectedType) return;
		const payload = { ...values, order: Number(values.order), dictTypeId: selectedType.id };
		if (editDataId) updateDataMut.mutate({ id: editDataId, ...payload });
		else createDataMut.mutate(payload);
	};

	return (
		<div className="flex gap-4 h-full">
			<Card className="w-[480px] shrink-0">
				<CardHeader>
					<div className="flex items-center justify-between">
						<span className="font-semibold">Dict Types</span>
						<Button size="sm" onClick={() => { setEditTypeId(null); setTypeTitle("New Type"); typeForm.reset({ ...DEFAULT_TYPE }); setTypeModal(true); }}>New</Button>
					</div>
				</CardHeader>
				<CardContent>
					<Table
						rowKey="id" size="small" loading={typesLoading} pagination={false}
						columns={typeColumns} dataSource={types}
						rowClassName={(record) => record.id === selectedType?.id ? "bg-primary/5" : "cursor-pointer"}
						onRow={(record) => ({ onClick: () => setSelectedType(record) })}
					/>
				</CardContent>
			</Card>

			<Card className="flex-1">
				<CardHeader>
					<div className="flex items-center justify-between">
						<span className="font-semibold">{selectedType ? `Items - ${selectedType.name}` : "Select a dict type"}</span>
						{selectedType && (
							<Button size="sm" onClick={() => { setEditDataId(null); setDataTitle("New Item"); dataForm.reset({ ...DEFAULT_DATA }); setDataModal(true); }}>New</Button>
						)}
					</div>
				</CardHeader>
				<CardContent>
					<Table rowKey="id" size="small" loading={itemsLoading} pagination={false} columns={dataColumns} dataSource={items} />
				</CardContent>
			</Card>

			<Dialog open={typeModal} onOpenChange={(open) => !open && setTypeModal(false)}>
				<DialogContent>
					<DialogHeader><DialogTitle>{typeTitle}</DialogTitle></DialogHeader>
					<Form {...typeForm}>
						<form onSubmit={typeForm.handleSubmit(onTypeSubmit)} className="space-y-4">
							<FormField control={typeForm.control} name="name" render={({ field }) => (<FormItem><FormLabel>Name</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={typeForm.control} name="code" render={({ field }) => (<FormItem><FormLabel>Code</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={typeForm.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.ENABLE)} id="dt-s-1" /><Label htmlFor="dt-s-1">Enable</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.DISABLE)} id="dt-s-2" /><Label htmlFor="dt-s-2">Disable</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={typeForm.control} name="desc" render={({ field }) => (<FormItem><FormLabel>Description</FormLabel><FormControl><Textarea {...field} /></FormControl></FormItem>)} />
							<DialogFooter>
								<Button variant="outline" type="button" onClick={() => setTypeModal(false)}>Cancel</Button>
								<Button type="submit">Save</Button>
							</DialogFooter>
						</form>
					</Form>
				</DialogContent>
			</Dialog>

			<Dialog open={dataModal} onOpenChange={(open) => !open && setDataModal(false)}>
				<DialogContent>
					<DialogHeader><DialogTitle>{dataTitle}</DialogTitle></DialogHeader>
					<Form {...dataForm}>
						<form onSubmit={dataForm.handleSubmit(onDataSubmit)} className="space-y-4">
							<FormField control={dataForm.control} name="label" render={({ field }) => (<FormItem><FormLabel>Label</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={dataForm.control} name="value" render={({ field }) => (<FormItem><FormLabel>Value</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={dataForm.control} name="order" render={({ field }) => (<FormItem><FormLabel>Order</FormLabel><FormControl><Input type="number" {...field} onChange={(e) => field.onChange(Number(e.target.value))} /></FormControl></FormItem>)} />
							<FormField control={dataForm.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.ENABLE)} id="dd-s-1" /><Label htmlFor="dd-s-1">Enable</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.DISABLE)} id="dd-s-2" /><Label htmlFor="dd-s-2">Disable</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={dataForm.control} name="desc" render={({ field }) => (<FormItem><FormLabel>Description</FormLabel><FormControl><Textarea {...field} /></FormControl></FormItem>)} />
							<DialogFooter>
								<Button variant="outline" type="button" onClick={() => setDataModal(false)}>Cancel</Button>
								<Button type="submit">Save</Button>
							</DialogFooter>
						</form>
					</Form>
				</DialogContent>
			</Dialog>
		</div>
	);
}
