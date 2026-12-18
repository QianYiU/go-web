import { useMutation } from "@tanstack/react-query";
import type { RcFile } from "antd/es/upload";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { type UpdateProfileInput, type UserResponse, updateProfileSchema } from "#/contracts/account";
import fileService from "@/api/services/fileService";
import userService from "@/api/services/userService";
import { UploadAvatar } from "@/components/upload";
import { useUserActions, useUserInfo } from "@/store/userStore";
import { Button } from "@/ui/button";
import { Card, CardContent } from "@/ui/card";
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/ui/form";
import { Input } from "@/ui/input";
import { sharedZodResolver } from "@/utils/shared-zod-resolver";

const toFormValues = (user: Partial<UserResponse>): UpdateProfileInput => ({
	username: user.username ?? "",
	nickname: user.nickname ?? "",
	email: user.email ?? "",
	phone: user.phone ?? "",
});

export default function GeneralTab() {
	const userInfo = useUserInfo();
	const { setUserInfo } = useUserActions();
	const [avatarFile, setAvatarFile] = useState<RcFile | null>(null);
	const form = useForm<UpdateProfileInput>({
		defaultValues: toFormValues(userInfo),
		resolver: sharedZodResolver<UpdateProfileInput>(updateProfileSchema),
	});

	const updateMutation = useMutation({
		mutationFn: async (values: UpdateProfileInput) => {
			const avatar = avatarFile ? (await fileService.upload(avatarFile)).url : undefined;
			return userService.updateProfile({ ...values, ...(avatar ? { avatar } : {}) });
		},
		onSuccess: (profile) => {
			setUserInfo(profile);
			setAvatarFile(null);
			form.reset(toFormValues(profile));
			toast.success("Profile updated successfully");
		},
	});

	return (
		<div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
			<div className="col-span-1">
				<Card className="flex-col items-center px-6! pb-10! pt-20!">
					<UploadAvatar
						value={userInfo.avatar}
						file={avatarFile}
						onFileChange={setAvatarFile}
						disabled={updateMutation.isPending}
					/>
				</Card>
			</div>
			<div className="col-span-1">
				<Card>
					<CardContent>
						<Form {...form}>
							<form className="space-y-6" onSubmit={form.handleSubmit((values) => updateMutation.mutate(values))}>
								<div className="grid grid-cols-1 gap-4 md:grid-cols-2">
									<FormField
										control={form.control}
										name="nickname"
										render={({ field }) => (
											<FormItem>
												<FormLabel>Display name</FormLabel>
												<FormControl>
													<Input {...field} />
												</FormControl>
												<FormMessage />
											</FormItem>
										)}
									/>
									<FormField
										control={form.control}
										name="username"
										render={({ field }) => (
											<FormItem>
												<FormLabel>Username</FormLabel>
												<FormControl>
													<Input {...field} />
												</FormControl>
												<FormMessage />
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
													<Input {...field} />
												</FormControl>
												<FormMessage />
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
												<FormMessage />
											</FormItem>
										)}
									/>
								</div>
								<div className="flex justify-end">
									<Button type="submit" disabled={updateMutation.isPending}>
										{updateMutation.isPending ? "Saving..." : "Save Changes"}
									</Button>
								</div>
							</form>
						</Form>
					</CardContent>
				</Card>
			</div>
		</div>
	);
}
