import { useMutation, useQuery } from "@tanstack/react-query";
import { Popconfirm, Table } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { resetPasswordSchema, type UserResponse } from "#/contracts/account";
import { BasicStatus } from "#/enum";
import type { CreateUserReq, UpdateUserReq } from "@/api/services/userService";
import userService from "@/api/services/userService";
import { PasswordRequirements } from "@/components/auth/password-requirements";
import { Icon } from "@/components/icon";
import { PrivateAvatar } from "@/components/upload/private-avatar";
import { queryClient } from "@/lib/query-client";
import { useUserInfo } from "@/store/userStore";
import { Badge } from "@/ui/badge";
import { Button } from "@/ui/button";
import { Card, CardContent, CardHeader } from "@/ui/card";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/ui/dialog";
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/ui/form";
import { Input } from "@/ui/input";
import { Label } from "@/ui/label";
import { RadioGroup, RadioGroupItem } from "@/ui/radio-group";

type UserFormValues = {
	id?: string;
	username: string;
	email: string;
	password: string;
	nickname?: string;
	phone?: string;
	gender?: number;
	status?: number;
};

type ResetPasswordValues = { password: string };

const DEFAULT_FORM: UserFormValues = {
	username: "",
	email: "",
	password: "",
	nickname: "",
	phone: "",
	gender: 0,
	status: BasicStatus.ENABLE,
};

export default function UserPage() {
	const { t } = useTranslation();
	const ownId = useUserInfo().id;
	const [page, setPage] = useState(1);
	const [pageSize, setPageSize] = useState(10);
	const [keyword, setKeyword] = useState("");
	const [modalOpen, setModalOpen] = useState(false);
	const [modalTitle, setModalTitle] = useState("New");
	const [editingId, setEditingId] = useState<string | null>(null);
	const [resettingUser, setResettingUser] = useState<UserResponse | null>(null);

	const form = useForm<UserFormValues>({ defaultValues: { ...DEFAULT_FORM } });

	const { data, isLoading } = useQuery({
		queryKey: ["users", page, pageSize, keyword],
		queryFn: () => userService.list({ page, pageSize, keyword: keyword || undefined }),
	});

	const createMutation = useMutation({
		mutationFn: (d: CreateUserReq) => userService.create(d),
		onSuccess: () => {
			toast.success("User created");
			queryClient.invalidateQueries({ queryKey: ["users"] });
			closeModal();
		},
	});

	const updateMutation = useMutation({
		mutationFn: ({ id, ...d }: UpdateUserReq & { id: string }) => userService.update(id, d),
		onSuccess: () => {
			toast.success("User updated");
			queryClient.invalidateQueries({ queryKey: ["users"] });
			closeModal();
		},
	});

	const deleteMutation = useMutation({
		mutationFn: (id: string) => userService.remove(id),
		onSuccess: () => {
			toast.success("User deleted");
			queryClient.invalidateQueries({ queryKey: ["users"] });
		},
	});
	const resetPasswordMutation = useMutation({
		mutationFn: ({ id, password }: { id: string; password: string }) => userService.resetPassword(id, { password }),
		onSuccess: () => {
			toast.success("Password reset");
			setResettingUser(null);
			resetPasswordForm.reset();
		},
	});
	const resetPasswordForm = useForm<ResetPasswordValues>({ defaultValues: { password: "" } });
	const validatePassword = (value: string) =>
		resetPasswordSchema.shape.password.safeParse(value).success || t("sys.login.passwordPolicy.invalid");

	const openCreate = () => {
		setEditingId(null);
		setModalTitle("New User");
		form.reset({ ...DEFAULT_FORM });
		setModalOpen(true);
	};

	const openEdit = (record: any) => {
		setEditingId(record.id);
		setModalTitle("Edit User");
		form.reset({
			id: record.id,
			username: record.username,
			email: record.email,
			nickname: record.nickname ?? "",
			phone: record.phone ?? "",
			gender: record.gender ?? 0,
			status: record.status ?? BasicStatus.ENABLE,
			password: "",
		});
		setModalOpen(true);
	};

	const closeModal = () => {
		setModalOpen(false);
		form.reset({ ...DEFAULT_FORM });
	};

	const onSubmit = (values: UserFormValues) => {
		if (editingId) {
			const payload: UpdateUserReq & { id: string } = {
				id: editingId,
				email: values.email,
				nickname: values.nickname,
				phone: values.phone,
				gender: values.gender,
				status: values.status,
			};
			updateMutation.mutate(payload);
		} else {
			createMutation.mutate({
				username: values.username,
				email: values.email,
				password: values.password,
			});
		}
	};

	const columns: ColumnsType<UserResponse> = [
		{
			title: "Name",
			dataIndex: "username",
			width: 250,
			render: (_, record) => (
				<div className="flex items-center gap-2">
					{record.id === ownId ? (
						<PrivateAvatar
							source={record.avatar}
							name={record.username}
							className="h-8 w-8 shrink-0 rounded-full object-cover"
						/>
					) : (
						<span
							className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-primary/10 font-semibold text-primary"
							aria-hidden="true"
						>
							{record.username.slice(0, 1).toUpperCase()}
						</span>
					)}
					<div className="flex flex-col">
						<span className="text-sm font-medium">{record.username}</span>
						<span className="text-xs text-text-secondary">{record.email}</span>
					</div>
				</div>
			),
		},
		{ title: "Nickname", dataIndex: "nickname", width: 120 },
		{ title: "Phone", dataIndex: "phone", width: 130 },
		{
			title: "Status",
			dataIndex: "status",
			align: "center",
			width: 100,
			render: (status) => (
				<Badge variant={status === BasicStatus.DISABLE ? "error" : "success"}>
					{status === BasicStatus.DISABLE ? "Disabled" : "Enabled"}
				</Badge>
			),
		},
		{
			title: "Created",
			dataIndex: "createdAt",
			width: 170,
			render: (v) => (v ? new Date(v).toLocaleString() : "-"),
		},
		{
			title: "Action",
			key: "operation",
			align: "center",
			width: 100,
			render: (_, record) => (
				<div className="flex w-full justify-center text-gray-500">
					{record.allowedActions?.includes("update") && (
						<Button variant="ghost" size="icon" onClick={() => openEdit(record)} aria-label="Edit user">
							<Icon icon="solar:pen-bold-duotone" size={18} />
						</Button>
					)}
					{record.allowedActions?.includes("resetPassword") && (
						<Button
							variant="ghost"
							size="icon"
							onClick={() => {
								setResettingUser(record);
								resetPasswordForm.reset();
							}}
							aria-label="Reset password"
						>
							<Icon icon="solar:key-bold-duotone" size={18} />
						</Button>
					)}
					{record.allowedActions?.includes("delete") && (
						<Popconfirm
							title="Delete this user?"
							onConfirm={() => deleteMutation.mutate(record.id)}
							okText="Yes"
							cancelText="No"
						>
							<Button variant="ghost" size="icon" aria-label="Delete user">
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
						<span className="text-lg font-semibold">User List</span>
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
					<Button onClick={openCreate}>New</Button>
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

			<Dialog open={modalOpen} onOpenChange={(open) => !open && closeModal()}>
				<DialogContent>
					<DialogHeader>
						<DialogTitle>{modalTitle}</DialogTitle>
					</DialogHeader>
					<Form {...form}>
						<form onSubmit={form.handleSubmit(onSubmit)} className="space-y-4">
							<FormField
								control={form.control}
								name="username"
								render={({ field }) => (
									<FormItem>
										<FormLabel>Username</FormLabel>
										<FormControl>
											<Input {...field} disabled={!!editingId} />
										</FormControl>
									</FormItem>
								)}
							/>
							<FormField
								control={form.control}
								name="email"
								render={({ field }) => (
									<FormItem>
										<FormLabel>Email</FormLabel>
										<FormControl>
											<Input type="email" {...field} />
										</FormControl>
									</FormItem>
								)}
							/>
							{!editingId && (
								<FormField
									control={form.control}
									name="password"
									rules={{ validate: validatePassword }}
									render={({ field }) => (
										<FormItem>
											<FormLabel>Password</FormLabel>
											<FormControl>
												<Input type="password" autoComplete="new-password" {...field} />
											</FormControl>
											<PasswordRequirements />
											<FormMessage />
										</FormItem>
									)}
								/>
							)}
							{editingId && (
								<>
									<FormField
										control={form.control}
										name="nickname"
										render={({ field }) => (
											<FormItem>
												<FormLabel>Nickname</FormLabel>
												<FormControl>
													<Input {...field} />
												</FormControl>
											</FormItem>
										)}
									/>
									<FormField
										control={form.control}
										name="phone"
										render={({ field }) => (
											<FormItem>
												<FormLabel>Phone</FormLabel>
												<FormControl>
													<Input {...field} />
												</FormControl>
											</FormItem>
										)}
									/>
									<FormField
										control={form.control}
										name="status"
										render={({ field }) => (
											<FormItem>
												<FormLabel>Status</FormLabel>
												<FormControl>
													<RadioGroup onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
														<div className="flex items-center gap-4">
															<div className="flex items-center space-x-1">
																<RadioGroupItem value={String(BasicStatus.ENABLE)} id="u-s-1" />
																<Label htmlFor="u-s-1">Enable</Label>
															</div>
															<div className="flex items-center space-x-1">
																<RadioGroupItem value={String(BasicStatus.DISABLE)} id="u-s-2" />
																<Label htmlFor="u-s-2">Disable</Label>
															</div>
														</div>
													</RadioGroup>
												</FormControl>
											</FormItem>
										)}
									/>
								</>
							)}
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

			<Dialog open={Boolean(resettingUser)} onOpenChange={(open) => !open && setResettingUser(null)}>
				<DialogContent>
					<DialogHeader>
						<DialogTitle>Reset password for {resettingUser?.username}</DialogTitle>
					</DialogHeader>
					<Form {...resetPasswordForm}>
						<form
							onSubmit={resetPasswordForm.handleSubmit(
								({ password }) => resettingUser && resetPasswordMutation.mutate({ id: resettingUser.id, password }),
							)}
							className="space-y-4"
						>
							<FormField
								control={resetPasswordForm.control}
								name="password"
								rules={{ validate: validatePassword }}
								render={({ field }) => (
									<FormItem>
										<FormLabel>New password</FormLabel>
										<FormControl>
											<Input type="password" autoComplete="new-password" {...field} />
										</FormControl>
										<PasswordRequirements />
										<FormMessage />
									</FormItem>
								)}
							/>
							<DialogFooter>
								<Button variant="outline" type="button" onClick={() => setResettingUser(null)}>
									Cancel
								</Button>
								<Button type="submit" disabled={resetPasswordMutation.isPending}>
									Reset password
								</Button>
							</DialogFooter>
						</form>
					</Form>
				</DialogContent>
			</Dialog>
		</Card>
	);
}
