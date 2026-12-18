import { z } from "zod";
import { dateTimeStringSchema } from "./common.ts";

export const loginLogResponseSchema = z
	.object({
		allowedActions: z.array(z.literal("delete")),
		id: z.string(),
		userId: z.string().nullable().optional(),
		username: z.string(),
		ip: z.string().nullable().optional(),
		userAgent: z.string().nullable().optional(),
		browser: z.string().nullable().optional(),
		os: z.string().nullable().optional(),
		location: z.string().nullable().optional(),
		loginType: z.number().int(),
		status: z.number().int(),
		message: z.string().nullable().optional(),
		createdAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "LoginLogResponse", title: "Login log response" });

export const operationLogResponseSchema = z
	.object({
		category: z.enum(["security", "operation"]),
		allowedActions: z.array(z.literal("delete")),
		id: z.string(),
		userId: z.string().nullable().optional(),
		username: z.string().nullable().optional(),
		module: z.string(),
		action: z.string(),
		method: z.string(),
		url: z.string(),
		ip: z.string().nullable().optional(),
		userAgent: z.string().nullable().optional(),
		params: z.string().nullable().optional(),
		result: z.string().nullable().optional(),
		status: z.number().int(),
		errorMsg: z.string().nullable().optional(),
		duration: z.number().int().nullable().optional(),
		createdAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "OperationLogResponse", title: "Operation log response" });

export const logCleanupResponseSchema = z
	.object({
		message: z.string(),
		deletedCount: z.number().int().nonnegative(),
		retentionDays: z.number().int().min(180),
		cutoff: dateTimeStringSchema,
		hasMore: z.boolean(),
	})
	.strict()
	.meta({ id: "LogCleanupResponse", title: "Expired log cleanup result" });

export type LogCleanupResponse = z.infer<typeof logCleanupResponseSchema>;
export type LoginLogResponse = z.infer<typeof loginLogResponseSchema>;
export type OperationLogResponse = z.infer<typeof operationLogResponseSchema>;
