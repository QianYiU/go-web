import { z } from "zod";

export const accountEmailSchema = z
	.string()
	.trim()
	.email("Invalid email format")
	.max(255)
	.transform((value) => value.toLowerCase());

/** Canonical user account identity, distinct from general contact email fields. */
export function normalizeAccountEmail(value: string): string {
	return accountEmailSchema.parse(value);
}

const emptyStringToUndefined = (value: unknown) => (value === "" ? undefined : value);

export const snowflakeIdSchema = z
	.string()
	.regex(/^\d{1,19}$/, "ID must contain 1 to 19 decimal digits")
	.refine(
		(value) => /^\d{1,19}$/.test(value) && BigInt(value) > 0n && BigInt(value) <= 9223372036854775807n,
		"ID must be between 1 and 9223372036854775807",
	)
	.meta({
		id: "SnowflakeId",
		title: "Snowflake ID",
		description:
			"A positive PostgreSQL bigint encoded as a decimal string (1–9223372036854775807); leading zeros are accepted",
		examples: ["1914862174822332416"],
	});
export const nullableSnowflakeIdSchema = z.preprocess(emptyStringToUndefined, snowflakeIdSchema.nullable().optional());
export const optionalStringSchema = (max?: number) =>
	z.preprocess(emptyStringToUndefined, (max ? z.string().max(max) : z.string()).optional());
export const optionalEmailSchema = z.preprocess(
	emptyStringToUndefined,
	z.string().email("Invalid email format").optional(),
);
export const optionalAccountEmailSchema = z.preprocess(emptyStringToUndefined, accountEmailSchema.optional());
export const statusSchema = z.coerce.number().int().min(0).max(1);
export const orderSchema = z.coerce.number().int();

export const paginationSchema = z
	.object({
		page: z.coerce.number().int().min(1).default(1),
		pageSize: z.coerce.number().int().min(1).max(100).default(10),
		orderBy: optionalStringSchema(),
		order: z.enum(["asc", "desc"]).default("desc"),
		keyword: optionalStringSchema(),
	})
	.meta({ id: "PaginationQuery", title: "Pagination query" });

export type PaginationInput = z.infer<typeof paginationSchema>;
export type PaginationParams = {
	page?: number;
	pageSize?: number;
	orderBy?: string;
	order?: "asc" | "desc";
	keyword?: string;
};

export type PaginatedResponse<T> = {
	list: T[];
	total: number;
	page: number;
	pageSize: number;
	totalPages: number;
};

export const dateTimeStringSchema = z.iso.datetime();

export const relationItemSchema = z
	.object({
		id: z.string(),
		name: z.string(),
		code: z.string(),
		status: z.number().optional(),
		desc: z.string().nullable().optional(),
		createdAt: dateTimeStringSchema.optional(),
		updatedAt: dateTimeStringSchema.optional(),
	})
	.strict()
	.meta({ id: "RelationItem", title: "Related resource" });

export const allowedActionSchema = z.enum(["update", "delete", "assignAccess", "resetPassword"]);

export const messageResponseSchema = z
	.object({
		message: z.string(),
	})
	.strict()
	.meta({ id: "MessageResponse", title: "Message response" });

export const emptyResponseDataSchema = z.null().meta({
	id: "EmptyResponseData",
	title: "Empty response data",
});

export const deletedCountResponseSchema = z.number().int().nonnegative().meta({
	id: "DeletedCountResponse",
	title: "Deleted item count",
});

export function createPaginatedResponseSchema<T extends z.ZodType>(itemSchema: T) {
	return z
		.object({
			list: z.array(itemSchema),
			total: z.number().int().nonnegative(),
			page: z.number().int().min(1),
			pageSize: z.number().int().min(1),
			totalPages: z.number().int().nonnegative(),
		})
		.strict();
}

export function createSuccessResponseSchema<T extends z.ZodType>(dataSchema: T) {
	return z
		.object({
			success: z.literal(true),
			status: z.literal(0),
			data: dataSchema,
			message: z.string(),
			timestamp: z.string().datetime(),
			traceId: z.string(),
		})
		.strict();
}

export type ApiResponse<T = unknown> = Omit<z.infer<ReturnType<typeof createSuccessResponseSchema>>, "data"> & {
	data: T;
};

export const validationErrorSchema = z
	.object({
		field: z.string(),
		message: z.string(),
	})
	.strict()
	.meta({ id: "ValidationError", title: "Validation error" });

export const errorResponseSchema = z
	.object({
		success: z.literal(false),
		status: z.literal(-1),
		message: z.string(),
		errors: z.array(validationErrorSchema).optional(),
		timestamp: z.string().datetime(),
		traceId: z.string(),
		path: z.string(),
	})
	.strict()
	.meta({ id: "ErrorResponse", title: "Error response" });

export type AllowedAction = z.infer<typeof allowedActionSchema>;
export type RelationItem = z.infer<typeof relationItemSchema>;
export type MessageResponse = z.infer<typeof messageResponseSchema>;
export type ErrorResponse = z.infer<typeof errorResponseSchema>;
