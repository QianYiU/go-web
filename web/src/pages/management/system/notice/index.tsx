import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createNoticeSchema } from "#/contracts/settings";
import type { CreateNoticeReq, UpdateNoticeReq } from "@/api/services/noticeService";
import noticeService from "@/api/services/noticeService";
import { useAuthCheck } from "@/components/auth/use-auth";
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

const NOTICE_TYPE_MAP: Record<number, string> = { 1: "Notice", 2: "Announcement" };

type NoticeFormValues = {
	title: string;
	content: string;
	type: number;
	status: number;
};

const DEFAULT_FORM: NoticeFormValues = { title: "", content: "", type: 1, status: 1 };

export default function NoticePage() {
	const { check } = useAuthCheck();
	const canEdit = check("notice:update");
	const canDelete = check("notice:delete");
	const [page, setPage] = useState(1);
	const [pageSize, setPageSize] = useState(10);
	const [keyword, setKeyword] = useState("");
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const form = useForm<NoticeFormValues>({ defaultValues: { ...DEFAULT_FORM }, resolver: sharedZodResolver<NoticeFormValues>(createNoticeSchema) });

	const { data, isLoading } = useQuery({
		queryKey: ["notices", page, pageSize, keyword],
		queryFn: () => noticeService.list({ page, pageSize, keyword: keyword || undefined }),
	});

	const createMutation = useMutation({
		mutationFn: (d: CreateNoticeReq) => noticeService.create(d),
		onSuccess: () => { toast.success("Notice created"); queryClient.invalidateQueries({ queryKey: ["notices"] }); closeModal(); },
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdateNoticeReq & { id: string }) => noticeService.update(id, d),
		onSuccess: () => { toast.success("Notice updated"); queryClient.invalidateQueries({ queryKey: ["notices"] }); closeModal(); },
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => noticeService.remove(id),
		onSuccess: () => { toast.success("Notice deleted"); queryClient.invalidateQueries({ queryKey: ["notices"] }); },
	});

	const openCreate = () => { setEditingId(null); setModalTitle("New Notice"); form.reset({ ...DEFAULT_FORM }); setModalOpen(true); };
	const openEdit = (r: any) => { setEditingId(r.id); setModalTitle("Edit Notice"); form.reset({ title: r.title, content: r.content ?? "", type: r.type ?? 1, status: r.status ?? 1 }); setModalOpen(true); };
	const closeModal = () => { setModalOpen(false); form.reset({ ...DEFAULT_FORM }); };

	const onSubmit = (values: NoticeFormValues) => {
		const payload = { ...values, type: Number(values.type), status: Number(values.status) };
		if (editingId) updateMutation.mutate({ id: editingId, ...payload });
		else createMutation.mutate(payload);
	};

	const columns: ColumnsType<any> = [
		{ title: "Title", dataIndex: "title", width: 250 },
		{
			title: "Type", dataIndex: "type", width: 120, align: "center",
			render: (t) => <Badge variant="info">{NOTICE_TYPE_MAP[t] ?? t}</Badge>,
		},
		{
			title: "Status", dataIndex: "status", align: "center", width: 100,
			render: (s) => <Badge variant={s === 1 ? "success" : "error"}>{s === 1 ? "Published" : "Draft"}</Badge>,
		},
		{
			title: "Created", dataIndex: "createdAt", width: 170,
			render: (v) => v ? new Date(v).toLocaleString() : "-",
		},
		{
			title: "Action", key: "operation", align: "center", width: 100, hidden: !canEdit && !canDelete,
			render: (_, record) => (
				<div className="flex w-full justify-center text-gray-500">
					{canEdit && (
						<Button variant="ghost" size="icon" aria-label="Edit notice" onClick={() => openEdit(record)}>
							<Icon icon="solar:pen-bold-duotone" size={18} />
						</Button>
					)}
					{canDelete && (
						<Popconfirm title="Delete this notice?" onConfirm={() => deleteMutation.mutate(record.id)} okText="Yes" cancelText="No">
							<Button variant="ghost" size="icon" aria-label="Delete notice">
								<Icon icon="mingcute:delete-2-fill" size={18} className="text-error!" />
							</Button>
						</Popconfirm>
					)}
				</div>
			),
		},
	];

	return (
		<Card>
			<CardHeader>
				<div className="flex items-center justify-between">
					<div className="flex items-center gap-2">
						<span className="text-lg font-semibold">Notice Management</span>
						<Input placeholder="Search..." className="ml-4 w-60" value={keyword} onChange={(e) => { setKeyword(e.target.value); setPage(1); }} />
					</div>
					{check("notice:create") && <Button onClick={openCreate}>New</Button>}
				</div>
			</CardHeader>
			<CardContent>
				<Table
					rowKey="id" size="small" loading={isLoading} scroll={{ x: "max-content" }}
					columns={columns} dataSource={data?.list ?? []}
					pagination={{
						current: page, pageSize, total: data?.total ?? 0, showSizeChanger: true,
						showTotal: (total) => `Total ${total}`,
						onChange: (p, ps) => { setPage(p); setPageSize(ps); },
					}}
				/>
			</CardContent>

			<Dialog open={modalOpen} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent>
					<DialogHeader><DialogTitle>{modalTitle}</DialogTitle></DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
							<FormField control={form.control} name="title" render={({ field }) => (<FormItem><FormLabel>Title</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="type" render={({ field }) => (
								<FormItem><FormLabel>Type</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value="1" id="n-t-1" /><Label htmlFor="n-t-1">Notice</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value="2" id="n-t-2" /><Label htmlFor="n-t-2">Announcement</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value="1" id="n-s-1" /><Label htmlFor="n-s-1">Published</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value="0" id="n-s-2" /><Label htmlFor="n-s-2">Draft</Label></div>
										</div>
									</RadioGroup>
								</FormControl></FormItem>
							)} />
							<FormField control={form.control} name="content" render={({ field }) => (<FormItem><FormLabel>Content</FormLabel><FormControl><Textarea rows={5} {...field} /></FormControl></FormItem>)} />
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
