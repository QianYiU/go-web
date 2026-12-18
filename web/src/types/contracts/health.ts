import { z } from "zod";
import { errorResponseSchema } from "./common.ts";

export const serviceHealthSchema = z
	.object({
		status: z.enum(["up", "down"]),
		responseTime: z.number().int().nonnegative().optional(),
		error: z.string().optional(),
	})
	.strict()
	.meta({ id: "ServiceHealth", title: "Dependency health" });

export const snowflakeHealthSchema = z
	.object({
		status: z.enum(["up", "down"]),
		generatedTotal: z.number().int().nonnegative(),
		failures: z.record(z.string(), z.number().int().nonnegative()),
		clockDriftMs: z.number().int().nonnegative(),
		remainingMs: z.number().int().nonnegative(),
		reservationsTotal: z.number().int().nonnegative(),
		reservationFailures: z.number().int().nonnegative(),
		reservationDurationMs: z.number().nonnegative(),
		lastErrorCode: z.string().nullable(),
	})
	.strict()
	.meta({ id: "SnowflakeHealth", title: "Snowflake ID generation health" });

export const healthResponseSchema = z
	.object({
		status: z.enum(["healthy", "unhealthy"]),
		version: z.string(),
		uptime: z.number().nonnegative(),
		timestamp: z.string().datetime(),
		services: z
			.object({
				database: serviceHealthSchema,
				cache: serviceHealthSchema,
				snowflake: snowflakeHealthSchema,
			})
			.strict(),
	})
	.strict()
	.meta({ id: "HealthResponse", title: "Application health" });

export const livenessResponseSchema = z
	.object({
		status: z.literal("ok"),
		timestamp: z.string().datetime(),
	})
	.strict()
	.meta({ id: "LivenessResponse", title: "Application liveness" });

export const healthErrorResponseSchema = errorResponseSchema
	.extend({
		data: healthResponseSchema,
	})
	.strict()
	.meta({ id: "HealthErrorResponse", title: "Unavailable dependencies" });

export type HealthErrorResponse = z.infer<typeof healthErrorResponseSchema>;
export type HealthResponse = z.infer<typeof healthResponseSchema>;
export type LivenessResponse = z.infer<typeof livenessResponseSchema>;
