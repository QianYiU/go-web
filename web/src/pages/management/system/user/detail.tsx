import userService from "@/api/services/userService";
import { PrivateAvatar } from "@/components/upload/private-avatar";
import { useParams } from "@/routes/hooks";
import { useUserInfo } from "@/store/userStore";
import { Badge } from "@/ui/badge";
import { Button } from "@/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/ui/card";
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { BasicStatus } from "#/enum";

const GENDER_LABELS = ["Unknown", "Male", "Female"] as const;

function DetailItem({ label, value }: { label: string; value: ReactNode }) {
	const displayValue = value === null || value === undefined || value === "" ? "-" : value;
	return (
		<div>
			<div className="text-sm text-muted-foreground">{label}</div>
			<div className="mt-1 break-words text-sm font-medium">{displayValue}</div>
		</div>
	);
}

function formatDate(value?: string) {
	return value ? new Date(value).toLocaleString() : "-";
}

export default function UserDetail() {
	const ownId = useUserInfo().id;
	const { id } = useParams();
	const userId = id ?? "";
	const {
		data: user,
		isLoading,
		isError,
		refetch,
	} = useQuery({
		queryKey: ["users", "detail", userId],
		queryFn: () => userService.findById(userId),
		enabled: userId.length > 0,
		retry: false,
	});

	if (!userId) {
		return (
			<Card>
				<CardHeader>
					<CardTitle>Invalid user</CardTitle>
					<CardDescription>The route does not contain a user ID.</CardDescription>
				</CardHeader>
			</Card>
		);
	}

	if (isLoading) {
		return (
			<Card>
				<CardHeader>
					<CardTitle>User details</CardTitle>
					<CardDescription>Loading user information...</CardDescription>
				</CardHeader>
			</Card>
		);
	}

	if (isError || !user) {
		return (
			<Card>
				<CardHeader>
					<CardTitle>Unable to load user</CardTitle>
					<CardDescription>The user may no longer exist or you may not have permission to view it.</CardDescription>
				</CardHeader>
				<CardContent>
					<Button variant="outline" onClick={() => void refetch()}>
						Retry
					</Button>
				</CardContent>
			</Card>
		);
	}

	return (
		<Card>
			<CardHeader className="border-b">
				<div className="flex items-center gap-4">
					{user.id === ownId ? (
						<PrivateAvatar source={user.avatar} name={user.username} className="h-14 w-14 rounded-full object-cover" />
					) : (
						<div
							className="flex h-14 w-14 items-center justify-center rounded-full bg-primary/10 text-xl font-semibold text-primary"
							aria-hidden="true"
						>
							{user.username.slice(0, 1).toUpperCase()}
						</div>
					)}
					<div>
						<div className="flex items-center gap-2">
							<CardTitle>{user.username}</CardTitle>
							<Badge variant={user.status === BasicStatus.DISABLE ? "error" : "success"}>
								{user.status === BasicStatus.DISABLE ? "Disabled" : "Enabled"}
							</Badge>
						</div>
						<CardDescription className="mt-1">{user.email}</CardDescription>
					</div>
				</div>
			</CardHeader>
			<CardContent className="grid gap-x-8 gap-y-6 sm:grid-cols-2 lg:grid-cols-3">
				<DetailItem label="User ID" value={user.id} />
				<DetailItem label="Nickname" value={user.nickname} />
				<DetailItem label="Phone" value={user.phone} />
				<DetailItem label="Gender" value={GENDER_LABELS[user.gender] ?? "-"} />
				<DetailItem label="Department ID" value={user.deptId} />
				<DetailItem label="Last login IP" value={user.lastLoginIp} />
				<DetailItem label="Last login" value={formatDate(user.lastLoginAt)} />
				<DetailItem label="Created" value={formatDate(user.createdAt)} />
				<DetailItem label="Updated" value={formatDate(user.updatedAt)} />
				<div className="sm:col-span-2 lg:col-span-3">
					<DetailItem label="Remark" value={user.remark} />
				</div>
			</CardContent>
		</Card>
	);
}
