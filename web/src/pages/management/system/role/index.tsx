import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table, Tree } from "antd";
import type { ColumnsType } from "antd/es/table";
import type { DataNode } from "antd/es/tree";
import type { Key } from "react";
import { useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { createRoleSchema } from "#/contracts/access";
import { BasicStatus } from "#/enum";
import type { MenuItem } from "@/api/services/menuService";
import menuService from "@/api/services/menuService";
import type { PermissionItem } from "@/api/services/permissionService";
import permissionService from "@/api/services/permissionService";
import type { CreateRoleReq, RoleAccessReq, RoleItem, UpdateRoleReq } from "@/api/services/roleService";
import roleService from "@/api/services/roleService";
import { Icon } from "@/components/icon";
import { queryClient } from "@/lib/query-client";
import { useUserPermissions } from "@/store/userStore";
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

type RoleFormValues = {
	name: string;
	code: string;
	order: number;
	status: number;
	desc: string;
};

const DEFAULT_FORM: RoleFormValues = { name: "", code: "", order: 0, status: BasicStatus.ENABLE, desc: "" };

const getCheckedKeys = (keys: Key[] | { checked: Key[]; halfChecked: Key[] }) =>
	(Array.isArray(keys) ? keys : keys.checked).map(String);

const buildPermissionTree = (permissions: PermissionItem[], assignableIds: ReadonlySet<string>): DataNode[] => {
	const childrenByParentId = new Map<string | null, PermissionItem[]>();
	for (const permission of permissions) {
		const children = childrenByParentId.get(permission.parentId) ?? [];
		children.push(permission);
		childrenByParentId.set(permission.parentId, children);
	}

	const build = (parentId: string | null): DataNode[] =>
		(childrenByParentId.get(parentId) ?? [])
			.sort((a, b) => (a.order ?? 0) - (b.order ?? 0))
			.map((permission) => ({
				key: permission.id,
				title: `${permission.name} (${permission.code})`,
				disabled: !assignableIds.has(permission.id),
				children: build(permission.id),
			}));

	return build(null);
};

const buildMenuTree = (menus: MenuItem[], assignableIds: ReadonlySet<string>): DataNode[] =>
	[...menus]
		.sort((a, b) => (a.order ?? 0) - (b.order ?? 0))
		.map((menu) => ({
			key: menu.id,
			title: `${menu.name} (${menu.code})`,
			disabled: !assignableIds.has(menu.id),
			children: buildMenuTree(menu.children ?? [], assignableIds),
		}));

export default function RolePage() {
	const permissionsForActor = useUserPermissions();
	const canAssignAccess = permissionsForActor.some((permission) => permission.code === "role:assign-access");
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const [accessOpen, setAccessOpen] = useState(false);
	const [accessRole, setAccessRole] = useState<RoleItem | null>(null);
	const [editedPermissionIds, setEditedPermissionIds] = useState<string[]>();
	const [editedMenuIds, setEditedMenuIds] = useState<string[]>();
	const accessRoleId = accessRole?.id;
	const form = useForm<RoleFormValues>({ defaultValues: { ...DEFAULT_FORM }, resolver: sharedZodResolver<RoleFormValues>(createRoleSchema) });

	const requireAccessRoleId = () => {
		if (!accessRoleId) throw new Error("Role is not selected");
		return accessRoleId;
	};

	const { data: roles = [], isLoading } = useQuery({
		queryKey: ["roles"],
		queryFn: () => roleService.list(),
	});

	const { data: permissions = [], isSuccess: permissionsReady } = useQuery({
		queryKey: ["permissions"],
		queryFn: () => permissionService.list(),
		enabled: accessOpen,
	});

	const { data: menus = [], isSuccess: menusReady } = useQuery({
		queryKey: ["menus", "all"],
		queryFn: () => menuService.treeAll(),
		enabled: accessOpen,
	});

	const { data: accessData, isSuccess: accessReady, isFetching: fetchingAccess } = useQuery({
		queryKey: ["role-access", accessRoleId],
		queryFn: () => roleService.getAccess(requireAccessRoleId()),
		enabled: accessOpen && Boolean(accessRoleId),
	});

	const assignablePermissionIds = useMemo(() => new Set(accessData?.assignablePermissionIds ?? []), [accessData?.assignablePermissionIds]);
	const assignableMenuIds = useMemo(() => new Set(accessData?.assignableMenuIds ?? []), [accessData?.assignableMenuIds]);
	const permissionTreeData = useMemo(() => buildPermissionTree(permissions, assignablePermissionIds), [permissions, assignablePermissionIds]);
	const menuTreeData = useMemo(() => buildMenuTree(menus, assignableMenuIds), [menus, assignableMenuIds]);

	// Menu ancestors returned by the API do not grant their other descendants.
	// Keep explicit selections independent, including while access data loads.
	const checkedPermissionIds = editedPermissionIds ?? accessData?.permissionIds ?? [];
	const checkedMenuIds = editedMenuIds ?? accessData?.menuIds ?? [];
	const canSaveAccess = canAssignAccess && accessReady && !fetchingAccess && permissionsReady && menusReady;

	const createMutation = useMutation({
		mutationFn: (d: CreateRoleReq) => roleService.create(d),
		onSuccess: () => { toast.success("Role created"); queryClient.invalidateQueries({ queryKey: ["roles"] }); closeModal(); },
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdateRoleReq & { id: string }) => roleService.update(id, d),
		onSuccess: () => { toast.success("Role updated"); queryClient.invalidateQueries({ queryKey: ["roles"] }); closeModal(); },
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => roleService.remove(id),
		onSuccess: () => { toast.success("Role deleted"); queryClient.invalidateQueries({ queryKey: ["roles"] }); },
	});

	const accessMutation = useMutation({
		mutationFn: (data: RoleAccessReq) => roleService.updateAccess(requireAccessRoleId(), data),
		onSuccess: () => {
			toast.success("Role access updated");
			queryClient.invalidateQueries({ queryKey: ["role-access", accessRoleId] });
			closeAccess();
		},
	});

	const openCreate = () => { setEditingId(null); setModalTitle("New Role"); form.reset({ ...DEFAULT_FORM }); setModalOpen(true); };
	const openEdit = (r: RoleItem) => { setEditingId(r.id); setModalTitle("Edit Role"); form.reset({ name: r.name, code: r.code, order: r.order ?? 0, status: r.status ?? 0, desc: r.desc ?? "" }); setModalOpen(true); };
	const closeModal = () => { setModalOpen(false); form.reset({ ...DEFAULT_FORM }); };
	const openAccess = (role: RoleItem) => {
		if (!canAssignAccess || !role.allowedActions?.includes("assignAccess")) return;
		setAccessRole(role);
		setEditedPermissionIds(undefined);
		setEditedMenuIds(undefined);
		setAccessOpen(true);
	};
	const closeAccess = () => { setAccessOpen(false); setAccessRole(null); };

	const onSubmit = (values: RoleFormValues) => {
		if (editingId) updateMutation.mutate({ id: editingId, ...values, order: Number(values.order) });
		else createMutation.mutate({ ...values, order: Number(values.order) });
	};

	const saveAccess = () => {
		if (!accessRole || !canSaveAccess) return;
		accessMutation.mutate({
			permissionIds: checkedPermissionIds.filter((id) => assignablePermissionIds.has(id)),
			menuIds: checkedMenuIds.filter((id) => assignableMenuIds.has(id)),
		});
	};

	const columns: ColumnsType<RoleItem> = [
		{ title: "Name", dataIndex: "name", width: 180 },
		{ title: "Code", dataIndex: "code", width: 180 },
		{ title: "Order", dataIndex: "order", width: 80, align: "center" },
		{
			title: "Status", dataIndex: "status", align: "center", width: 100,
			render: (s) => <Badge variant={s === BasicStatus.DISABLE ? "error" : "success"}>{s === BasicStatus.DISABLE ? "Disabled" : "Enabled"}</Badge>,
		},
		{ title: "Description", dataIndex: "desc", ellipsis: true },
		{
			title: "Action", key: "operation", align: "center", width: 136,
			render: (_, record) => (
				<div className="flex w-full justify-center text-gray-500">
					{canAssignAccess && record.allowedActions?.includes("assignAccess") && <Button variant="ghost" size="icon" onClick={() => openAccess(record)} aria-label="Manage role access"><Icon icon="solar:shield-keyhole-bold-duotone" size={18} /></Button>}
					{record.allowedActions?.includes("update") && <Button variant="ghost" size="icon" onClick={() => openEdit(record)} aria-label="Edit role"><Icon icon="solar:pen-bold-duotone" size={18} /></Button>}
					{record.allowedActions?.includes("delete") && <Popconfirm title="Delete this role?" onConfirm={() => deleteMutation.mutate(record.id)} okText="Yes" cancelText="No">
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
					<span className="text-lg font-semibold">Role List</span>
					<Button onClick={openCreate}>New</Button>
				</div>
			</CardHeader>
			<CardContent>
				<Table rowKey="id" size="small" loading={isLoading} scroll={{ x: "max-content" }} pagination={false} columns={columns} dataSource={roles} />
			</CardContent>

			<Dialog open={modalOpen} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent>
					<DialogHeader><DialogTitle>{modalTitle}</DialogTitle></DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
							<FormField control={form.control} name="name" render={({ field }) => (<FormItem><FormLabel>Name</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="code" render={({ field }) => (<FormItem><FormLabel>Code</FormLabel><FormControl><Input {...field} disabled={Boolean(editingId)} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="order" render={({ field }) => (<FormItem><FormLabel>Order</FormLabel><FormControl><Input type="number" {...field} onChange={(e) => field.onChange(Number(e.target.value))} /></FormControl></FormItem>)} />
							<FormField control={form.control} name="status" render={({ field }) => (
								<FormItem><FormLabel>Status</FormLabel><FormControl>
									<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
										<div className="flex items-center gap-4">
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.ENABLE)} id="r-s-1" /><Label htmlFor="r-s-1">Enable</Label></div>
											<div className="flex items-center space-x-1"><RadioGroupItem value={String(BasicStatus.DISABLE)} id="r-s-2" /><Label htmlFor="r-s-2">Disable</Label></div>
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

			<Dialog open={accessOpen} onOpenChange={(open) => !open && closeAccess()}>
				<DialogContent className="max-w-3xl">
					<DialogHeader><DialogTitle>{accessRole?.name ?? "Role Access"}</DialogTitle></DialogHeader>
					<div className="grid gap-4 md:grid-cols-2">
						<div className="min-h-80 rounded-md border p-3">
							<div className="mb-3 text-sm font-medium">Permissions</div>
							<Tree
								checkable
								checkStrictly
								blockNode
								height={320}
								treeData={permissionTreeData}
								checkedKeys={checkedPermissionIds}
								disabled={!canSaveAccess || accessMutation.isPending}
								onCheck={(keys) => setEditedPermissionIds(getCheckedKeys(keys))}
							/>
						</div>
						<div className="min-h-80 rounded-md border p-3">
							<div className="mb-3 text-sm font-medium">Menus</div>
							<Tree
								checkable
								checkStrictly
								blockNode
								height={320}
								treeData={menuTreeData}
								checkedKeys={checkedMenuIds}
								disabled={!canSaveAccess || accessMutation.isPending}
								onCheck={(keys) => setEditedMenuIds(getCheckedKeys(keys))}
							/>
						</div>
					</div>
					<DialogFooter>
						<Button variant="outline" type="button" onClick={closeAccess}>Cancel</Button>
						<Button type="button" disabled={!canSaveAccess || accessMutation.isPending} onClick={saveAccess}>Save</Button>
					</DialogFooter>
				</DialogContent>
			</Dialog>
		</Card>
	);
}
