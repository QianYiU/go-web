import { z } from "zod";
import { dateTimeStringSchema, optionalStringSchema, orderSchema, snowflakeIdSchema, statusSchema } from "./common.ts";

export const createDictTypeSchema = z
	.object({
		name: z.string().min(1, "Name is required").max(100),
		code: z.string().min(1, "Code is required").max(100),
		status: statusSchema.default(1),
		desc: optionalStringSchema(),
	})
	.meta({
		id: "CreateDictTypeRequest",
		title: "Create dictionary type request",
	});

export const updateDictTypeSchema = createDictTypeSchema.partial().meta({
	id: "UpdateDictTypeRequest",
	title: "Update dictionary type request",
});

export const createDictItemSchema = z
	.object({
		dictTypeId: snowflakeIdSchema,
		label: z.string().min(1, "Label is required").max(100),
		value: z.string().min(1, "Value is required").max(100),
		order: orderSchema.default(0),
		status: statusSchema.default(1),
		cssClass: optionalStringSchema(100),
		tagType: optionalStringSchema(50),
		desc: optionalStringSchema(),
	})
	.meta({
		id: "CreateDictItemRequest",
		title: "Create dictionary item request",
	});

export const updateDictItemSchema = createDictItemSchema.partial().meta({
	id: "UpdateDictItemRequest",
	title: "Update dictionary item request",
});

export const createNoticeSchema = z
	.object({
		title: z.string().min(1, "Title is required").max(200),
		content: z.string().min(1, "Content is required"),
		type: z.coerce.number().int().min(1).max(2).default(1),
		status: statusSchema.default(1),
	})
	.meta({ id: "CreateNoticeRequest", title: "Create notice request" });

export const updateNoticeSchema = createNoticeSchema
	.partial()
	.meta({ id: "UpdateNoticeRequest", title: "Update notice request" });

export const sysConfigTypeSchema = z.enum(["string", "number", "boolean", "json"]);

export const createSysConfigSchema = z
	.object({
		name: z.string().min(1, "Name is required").max(100),
		key: z.string().min(1, "Key is required").max(100),
		value: z.string().min(1, "Value is required"),
		type: sysConfigTypeSchema.default("string"),
		desc: optionalStringSchema(),
	})
	.meta({
		id: "CreateSysConfigRequest",
		title: "Create system config request",
	});

export const updateSysConfigSchema = createSysConfigSchema.partial().meta({
	id: "UpdateSysConfigRequest",
	title: "Update system config request",
});

export const dictItemResponseSchema = z
	.object({
		id: z.string(),
		dictTypeId: z.string(),
		label: z.string(),
		value: z.string(),
		order: z.number().int(),
		status: z.number().int(),
		cssClass: z.string().nullable(),
		tagType: z.string().nullable(),
		desc: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "DictItemResponse", title: "Dictionary item response" });

export const dictTypeResponseSchema = z
	.object({
		id: z.string(),
		name: z.string(),
		code: z.string(),
		status: z.number().int(),
		desc: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
		items: z.array(dictItemResponseSchema).optional(),
	})
	.strict()
	.meta({ id: "DictTypeResponse", title: "Dictionary type response" });

export const noticeResponseSchema = z
	.object({
		id: z.string(),
		title: z.string(),
		content: z.string(),
		type: z.number().int(),
		status: z.number().int(),
		createdBy: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "NoticeResponse", title: "Notice response" });

export const sysConfigResponseSchema = z
	.object({
		id: z.string(),
		name: z.string(),
		key: z.string(),
		value: z.string(),
		type: sysConfigTypeSchema,
		isBuiltIn: z.boolean(),
		readOnly: z.boolean(),
		readOnlyReason: z.string().nullable(),
		desc: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "SysConfigResponse", title: "System config response" });

export type CreateDictTypeInput = z.infer<typeof createDictTypeSchema>;
export type UpdateDictTypeInput = z.infer<typeof updateDictTypeSchema>;
export type CreateDictItemInput = z.infer<typeof createDictItemSchema>;
export type UpdateDictItemInput = z.infer<typeof updateDictItemSchema>;
export type CreateNoticeInput = z.infer<typeof createNoticeSchema>;
export type UpdateNoticeInput = z.infer<typeof updateNoticeSchema>;
export type SysConfigType = z.infer<typeof sysConfigTypeSchema>;
export type CreateSysConfigInput = z.infer<typeof createSysConfigSchema>;
export type UpdateSysConfigInput = z.infer<typeof updateSysConfigSchema>;
export type DictItemResponse = z.infer<typeof dictItemResponseSchema>;
export type DictTypeResponse = z.infer<typeof dictTypeResponseSchema>;
export type NoticeResponse = z.infer<typeof noticeResponseSchema>;
export type SysConfigResponse = z.infer<typeof sysConfigResponseSchema>;
