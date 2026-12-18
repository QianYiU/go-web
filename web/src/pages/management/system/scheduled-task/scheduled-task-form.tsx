import { useMutation } from "@tanstack/react-query";
import { Select } from "antd";
import { useEffect, useMemo } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import {
	type CreateScheduledTaskInput,
	createScheduledTaskSchema,
	type ScheduledTaskHandlerMetadata,
	type ScheduledTaskResponse,
} from "#/contracts/scheduled-task";
import scheduledTaskService from "@/api/services/scheduledTaskService";
import { Button } from "@/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/ui/dialog";
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/ui/form";
import { Input } from "@/ui/input";
import { Label } from "@/ui/label";
import { Switch } from "@/ui/switch";
import { Textarea } from "@/ui/textarea";

type TaskFormValues = {
	name: string;
	handlerKey: string;
	parametersText: string;
	cronExpression: string;
	timezone: string;
	status: number;
	timeoutMs: number;
	description: string;
};

type ScheduledTaskFormProps = {
	open: boolean;
	task: ScheduledTaskResponse | null;
	handlers: ScheduledTaskHandlerMetadata[];
	isSaving: boolean;
	onOpenChange: (open: boolean) => void;
	onSave: (payload: CreateScheduledTaskInput) => void;
};

const fallbackTimezones = ["Asia/Shanghai", "UTC", "America/New_York", "Europe/London"];
const timezoneNames =
	typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : fallbackTimezones;
const timezoneOptions = timezoneNames.map((timezone) => ({ label: timezone, value: timezone }));

function defaultTimezone() {
	return Intl.DateTimeFormat().resolvedOptions().timeZone || "Asia/Shanghai";
}

function createDefaults(task: ScheduledTaskResponse | null): TaskFormValues {
	return {
		name: task?.name ?? "",
		handlerKey: task?.handlerKey ?? "",
		parametersText: JSON.stringify(task?.parameters ?? {}, null, 2),
		cronExpression: task?.cronExpression ?? "0 0 * * *",
		timezone: task?.timezone ?? defaultTimezone(),
		status: task?.status ?? 0,
		timeoutMs: task?.timeoutMs ?? 300_000,
		description: task?.description ?? "",
	};
}

export function ScheduledTaskForm({ open, task, handlers, isSaving, onOpenChange, onSave }: ScheduledTaskFormProps) {
	const { t, i18n } = useTranslation();
	const form = useForm<TaskFormValues>({ defaultValues: createDefaults(task) });
	const handlerKey = form.watch("handlerKey");
	const selectedHandler = useMemo(() => handlers.find((handler) => handler.key === handlerKey), [handlerKey, handlers]);

	useEffect(() => {
		if (open) form.reset(createDefaults(task));
	}, [form, open, task]);

	const previewMutation = useMutation({
		mutationFn: () =>
			scheduledTaskService.preview({
				cronExpression: form.getValues("cronExpression"),
				timezone: form.getValues("timezone"),
			}),
	});

	const submit = (values: TaskFormValues) => {
		let parameters: Record<string, unknown>;
		try {
			const parsed = JSON.parse(values.parametersText) as unknown;
			if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") throw new Error();
			parameters = parsed as Record<string, unknown>;
		} catch {
			form.setError("parametersText", { message: t("scheduledTask.form.invalidJson") });
			return;
		}

		const result = createScheduledTaskSchema.safeParse({
			name: values.name,
			handlerKey: values.handlerKey,
			parameters,
			cronExpression: values.cronExpression,
			timezone: values.timezone,
			status: values.status,
			timeoutMs: values.timeoutMs,
			description: values.description || undefined,
		});
		if (!result.success) {
			for (const issue of result.error.issues) {
				const field = issue.path[0] === "parameters" ? "parametersText" : issue.path[0];
				if (typeof field === "string" && field in values) {
					form.setError(field as keyof TaskFormValues, { message: issue.message });
				}
			}
			return;
		}
		onSave(result.data);
	};

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-3xl">
				<DialogHeader>
					<DialogTitle>{task ? t("scheduledTask.form.editTitle") : t("scheduledTask.form.createTitle")}</DialogTitle>
					<DialogDescription>{t("scheduledTask.form.description")}</DialogDescription>
				</DialogHeader>

				<Form {...form}>
					<form className="space-y-5" onSubmit={form.handleSubmit(submit)}>
						<div className="grid gap-4 sm:grid-cols-2">
							<FormField
								control={form.control}
								name="name"
								rules={{ required: t("scheduledTask.form.required") }}
								render={({ field }) => (
									<FormItem>
										<FormLabel>{t("scheduledTask.fields.name")}</FormLabel>
										<FormControl>
											<Input {...field} autoFocus />
										</FormControl>
										<FormMessage />
									</FormItem>
								)}
							/>
							<FormField
								control={form.control}
								name="handlerKey"
								rules={{ required: t("scheduledTask.form.required") }}
								render={({ field }) => (
									<FormItem>
										<FormLabel>{t("scheduledTask.fields.handler")}</FormLabel>
										<FormControl>
											<Select
												className="w-full"
												showSearch
												optionFilterProp="label"
												options={handlers.map((handler) => ({
													label: `${handler.name} · ${handler.key}`,
													value: handler.key,
												}))}
												value={field.value || undefined}
												onChange={field.onChange}
											/>
										</FormControl>
										<FormMessage />
									</FormItem>
								)}
							/>
						</div>

						{selectedHandler ? (
							<div className="rounded-lg border bg-muted/40 px-4 py-3 text-sm">
								<div className="font-medium">{selectedHandler.name}</div>
								<div className="mt-1 text-muted-foreground">{selectedHandler.description}</div>
								<button
									type="button"
									className="mt-2 text-primary underline-offset-4 hover:underline"
									onClick={() =>
										form.setValue("parametersText", JSON.stringify(selectedHandler.parameterExample, null, 2))
									}
								>
									{t("scheduledTask.form.useExample")}
								</button>
							</div>
						) : null}

						<FormField
							control={form.control}
							name="parametersText"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t("scheduledTask.fields.parameters")}</FormLabel>
									<FormControl>
										<Textarea {...field} rows={6} className="font-mono text-xs" spellCheck={false} />
									</FormControl>
									<FormMessage />
								</FormItem>
							)}
						/>

						<div className="grid gap-4 sm:grid-cols-[1fr_1fr_auto]">
							<FormField
								control={form.control}
								name="cronExpression"
								rules={{ required: t("scheduledTask.form.required") }}
								render={({ field }) => (
									<FormItem>
										<FormLabel>{t("scheduledTask.fields.cron")}</FormLabel>
										<FormControl>
											<Input {...field} className="font-mono" placeholder="0 0 * * *" />
										</FormControl>
										<FormMessage />
									</FormItem>
								)}
							/>
							<FormField
								control={form.control}
								name="timezone"
								rules={{ required: t("scheduledTask.form.required") }}
								render={({ field }) => (
									<FormItem>
										<FormLabel>{t("scheduledTask.fields.timezone")}</FormLabel>
										<FormControl>
											<Select
												className="w-full"
												showSearch
												optionFilterProp="label"
												options={timezoneOptions}
												value={field.value}
												onChange={field.onChange}
											/>
										</FormControl>
										<FormMessage />
									</FormItem>
								)}
							/>
							<div className="flex items-end">
								<Button
									type="button"
									variant="outline"
									onClick={() => previewMutation.mutate()}
									disabled={previewMutation.isPending}
								>
									{t("scheduledTask.form.preview")}
								</Button>
							</div>
						</div>

						{previewMutation.data ? (
							<div className="rounded-lg border px-4 py-3">
								<div className="mb-3 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
									{t("scheduledTask.form.nextFive")}
								</div>
								<div className="ml-1 border-l border-primary/30 pl-5">
									{previewMutation.data.nextRuns.map((date, index) => (
										<div key={date} className="relative pb-3 font-mono text-sm last:pb-0">
											<span
												className={`absolute -left-[1.47rem] top-1 size-2 rounded-full ${index === 0 ? "bg-primary ring-4 ring-primary/15" : "bg-muted-foreground/45"}`}
											/>
											{new Intl.DateTimeFormat(i18n.language.replaceAll("_", "-"), {
												dateStyle: "medium",
												timeStyle: "medium",
												timeZone: form.getValues("timezone"),
											}).format(new Date(date))}
										</div>
									))}
								</div>
							</div>
						) : null}

						<div className="grid gap-4 sm:grid-cols-[1fr_auto]">
							<FormField
								control={form.control}
								name="description"
								render={({ field }) => (
									<FormItem>
										<FormLabel>{t("scheduledTask.fields.description")}</FormLabel>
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
									<FormItem className="flex min-w-28 flex-col justify-end gap-3">
										<FormLabel>{t("scheduledTask.fields.status")}</FormLabel>
										<div className="flex h-9 items-center gap-2">
											<Switch
												checked={field.value === 1}
												onCheckedChange={(checked) => field.onChange(checked ? 1 : 0)}
											/>
											<Label>
												{field.value === 1 ? t("scheduledTask.status.enabled") : t("scheduledTask.status.disabled")}
											</Label>
										</div>
									</FormItem>
								)}
							/>
						</div>

						<FormField
							control={form.control}
							name="timeoutMs"
							render={({ field }) => (
								<FormItem>
									<FormLabel>{t("scheduledTask.fields.timeoutSeconds")}</FormLabel>
									<FormControl>
										<Input
											type="number"
											min={1}
											max={3600}
											value={field.value / 1000}
											onChange={(event) => field.onChange(Number(event.target.value) * 1000)}
										/>
									</FormControl>
									<FormMessage />
								</FormItem>
							)}
						/>
						<DialogFooter>
							<Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
								{t("scheduledTask.actions.cancel")}
							</Button>
							<Button type="submit" disabled={isSaving}>
								{t("scheduledTask.actions.save")}
							</Button>
						</DialogFooter>
					</form>
				</Form>
			</DialogContent>
		</Dialog>
	);
}
