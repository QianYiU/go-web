import { z } from "zod";
import {
	dateTimeStringSchema,
	optionalStringSchema,
	paginationSchema,
	snowflakeIdSchema,
	statusSchema,
} from "./common.ts";

export const scheduledTaskRunStatusSchema = z.enum(["QUEUED", "RUNNING", "SUCCESS", "FAILED", "SKIPPED"]);

export const scheduledTaskTriggerTypeSchema = z.enum(["SCHEDULED", "MANUAL", "RECOVERY"]);

export const scheduledTaskParametersSchema = z
	.record(z.string(), z.unknown())
	.default({})
	.superRefine((parameters, ctx) => {
		const size = new TextEncoder().encode(JSON.stringify(parameters)).length;
		if (size > 16 * 1024) {
			ctx.addIssue({
				code: "custom",
				message: "Task parameters must not exceed 16 KiB",
			});
		}
	});

export const createScheduledTaskSchema = z
	.object({
		name: z.string().trim().min(1, "Name is required").max(100),
		handlerKey: z.string().trim().min(1, "Handler is required").max(100),
		parameters: scheduledTaskParametersSchema,
		cronExpression: z.string().trim().min(1, "Cron expression is required").max(100),
		timezone: z.string().trim().min(1, "Timezone is required").max(64),
		status: statusSchema.default(0),
		description: optionalStringSchema(1000),
		timeoutMs: z.number().int().min(1000).max(3600000).default(300000),
	})
	.meta({
		id: "CreateScheduledTaskRequest",
		title: "Create scheduled task request",
	});

export const updateScheduledTaskSchema = createScheduledTaskSchema
	.partial()
	.extend({ expectedVersion: z.number().int().positive() })
	.meta({
		id: "UpdateScheduledTaskRequest",
		title: "Update scheduled task request",
	});

export const updateScheduledTaskStatusSchema = z
	.object({
		status: statusSchema,
		expectedVersion: z.number().int().positive(),
	})
	.meta({
		id: "UpdateScheduledTaskStatusRequest",
		title: "Update scheduled task status request",
	});

export const scheduledTaskVersionSchema = z
	.object({
		expectedVersion: z.coerce.number().int().positive(),
	})
	.meta({ id: "ScheduledTaskVersion", title: "Expected task version" });

export const scheduledTaskListQuerySchema = paginationSchema
	.extend({
		status: statusSchema.optional(),
		handlerKey: optionalStringSchema(100),
	})
	.meta({ id: "ScheduledTaskListQuery", title: "Scheduled task list query" });

export const scheduledTaskRunListQuerySchema = paginationSchema
	.extend({
		taskId: snowflakeIdSchema.optional(),
		status: scheduledTaskRunStatusSchema.optional(),
		triggerType: scheduledTaskTriggerTypeSchema.optional(),
		startedFrom: z.string().datetime().optional(),
		startedTo: z.string().datetime().optional(),
	})
	.meta({
		id: "ScheduledTaskRunListQuery",
		title: "Scheduled task run list query",
	});

export const scheduledTaskPreviewSchema = createScheduledTaskSchema
	.pick({
		cronExpression: true,
		timezone: true,
	})
	.meta({
		id: "ScheduledTaskPreviewRequest",
		title: "Scheduled task preview request",
	});

export const scheduledTaskResponseSchema = z
	.object({
		version: z.number().int().positive(),
		timeoutMs: z.number().int().min(1000).max(3600000),
		syncStatus: z.enum(["PENDING", "SYNCED", "FAILED"]),
		id: z.string(),
		name: z.string(),
		handlerKey: z.string(),
		parameters: z.record(z.string(), z.unknown()),
		cronExpression: z.string(),
		timezone: z.string(),
		status: z.number().int(),
		description: z.string().nullable(),
		lastRunAt: dateTimeStringSchema.nullable(),
		lastRunStatus: scheduledTaskRunStatusSchema.nullable(),
		nextRunAt: dateTimeStringSchema.nullable(),
		createdBy: z.string().nullable(),
		updatedBy: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "ScheduledTaskResponse", title: "Scheduled task response" });

export const scheduledTaskRunResponseSchema = z
	.object({
		executionKey: z.string(),
		definitionVersion: z.number().int().nonnegative(),
		attemptCount: z.number().int().nonnegative(),
		id: z.string(),
		taskId: z.string().nullable(),
		taskName: z.string(),
		handlerKey: z.string(),
		parameters: z.record(z.string(), z.unknown()),
		triggerType: scheduledTaskTriggerTypeSchema,
		status: scheduledTaskRunStatusSchema,
		scheduledAt: dateTimeStringSchema.nullable(),
		startedAt: dateTimeStringSchema.nullable(),
		finishedAt: dateTimeStringSchema.nullable(),
		durationMs: z.number().int().nullable(),
		bullJobId: z.string().nullable(),
		output: z.unknown().nullable(),
		errorMessage: z.string().nullable(),
		errorStack: z.string().nullable(),
		skipReason: z.string().nullable(),
		triggeredBy: z.string().nullable(),
		createdAt: dateTimeStringSchema,
	})
	.strict()
	.meta({
		id: "ScheduledTaskRunResponse",
		title: "Scheduled task run response",
	});

export const scheduledTaskHandlerMetadataSchema = z
	.object({
		key: z.string(),
		name: z.string(),
		description: z.string(),
		parameterExample: z.record(z.string(), z.unknown()),
	})
	.strict()
	.meta({
		id: "ScheduledTaskHandlerMetadata",
		title: "Scheduled task handler",
	});

export const scheduledTaskPreviewResponseSchema = z
	.object({
		nextRuns: z.array(dateTimeStringSchema),
	})
	.strict()
	.meta({
		id: "ScheduledTaskPreviewResponse",
		title: "Scheduled task preview",
	});

export type ScheduledTaskVersionInput = z.infer<typeof scheduledTaskVersionSchema>;
export type CreateScheduledTaskInput = z.infer<typeof createScheduledTaskSchema>;
export type UpdateScheduledTaskInput = z.infer<typeof updateScheduledTaskSchema>;
export type UpdateScheduledTaskStatusInput = z.infer<typeof updateScheduledTaskStatusSchema>;
export type ScheduledTaskListQuery = z.infer<typeof scheduledTaskListQuerySchema>;
export type ScheduledTaskRunListQuery = z.infer<typeof scheduledTaskRunListQuerySchema>;
export type ScheduledTaskPreviewInput = z.infer<typeof scheduledTaskPreviewSchema>;
export type ScheduledTaskRunStatus = z.infer<typeof scheduledTaskRunStatusSchema>;
export type ScheduledTaskTriggerType = z.infer<typeof scheduledTaskTriggerTypeSchema>;
export type ScheduledTaskResponse = z.infer<typeof scheduledTaskResponseSchema>;
export type ScheduledTaskRunResponse = z.infer<typeof scheduledTaskRunResponseSchema>;
export type ScheduledTaskHandlerMetadata = z.infer<typeof scheduledTaskHandlerMetadataSchema>;
export type ScheduledTaskPreviewResponse = z.infer<typeof scheduledTaskPreviewResponseSchema>;
