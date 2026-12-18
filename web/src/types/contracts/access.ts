import { z } from "zod";
import {
	allowedActionSchema,
	dateTimeStringSchema,
	nullableSnowflakeIdSchema,
	optionalStringSchema,
	orderSchema,
	snowflakeIdSchema,
	statusSchema,
} from "./common.ts";

export const createMenuSchema = z
	.object({
		parentId: nullableSnowflakeIdSchema,
		name: z.string().min(1, "Name is required").max(100),
		code: z.string().min(1, "Code is required").max(50),
		type: z.coerce.number().int().min(0).max(3),
		path: optionalStringSchema(255),
		icon: optionalStringSchema(100),
		component: optionalStringSchema(255),
		redirect: optionalStringSchema(255),
		order: orderSchema.default(0),
		status: statusSchema.default(1),
		hidden: z.coerce.boolean().default(false),
		disabled: z.coerce.boolean().default(false),
		keepAlive: z.coerce.boolean().default(false),
		affix: z.coerce.boolean().default(false),
		externalLink: optionalStringSchema(500),
		caption: optionalStringSchema(200),
	})
	.meta({ id: "CreateMenuRequest", title: "Create menu request" });

export const updateMenuSchema = createMenuSchema
	.partial()
	.meta({ id: "UpdateMenuRequest", title: "Update menu request" });

export const createRoleSchema = z
	.object({
		name: z.string().min(1, "Name is required").max(100),
		code: z.string().min(1, "Code is required").max(50),
		status: statusSchema.default(1),
		order: orderSchema.default(0),
		desc: optionalStringSchema(),
	})
	.meta({ id: "CreateRoleRequest", title: "Create role request" });

export const updateRoleSchema = createRoleSchema
	.partial()
	.meta({ id: "UpdateRoleRequest", title: "Update role request" });

export const roleAccessSchema = z
	.object({
		permissionIds: z.array(snowflakeIdSchema).default([]),
		menuIds: z.array(snowflakeIdSchema).default([]),
	})
	.meta({ id: "RoleAccess", title: "Role access assignments" });

export const roleAccessResponseSchema = z
	.object({
		permissionIds: z.array(snowflakeIdSchema),
		menuIds: z.array(snowflakeIdSchema),
		assignablePermissionIds: z.array(snowflakeIdSchema),
		assignableMenuIds: z.array(snowflakeIdSchema),
	})
	.strict()
	.meta({ id: "RoleAccessResponse", title: "Role access response" });

export const createPermissionSchema = z
	.object({
		parentId: nullableSnowflakeIdSchema,
		name: z.string().min(1, "Name is required").max(100),
		code: z.string().min(1, "Code is required").max(100),
		type: z.coerce.number().int().min(1).max(3).default(1),
		order: orderSchema.default(0),
		status: statusSchema.default(1),
		desc: optionalStringSchema(),
	})
	.meta({ id: "CreatePermissionRequest", title: "Create permission request" });

export const updatePermissionSchema = createPermissionSchema
	.partial()
	.meta({ id: "UpdatePermissionRequest", title: "Update permission request" });

export const roleResponseSchema = z
	.object({
		systemKey: z.literal("super_admin").nullable().optional(),
		allowedActions: z.array(allowedActionSchema).optional(),
		id: z.string(),
		name: z.string(),
		code: z.string(),
		status: z.number().int(),
		order: z.number().int(),
		desc: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "RoleResponse", title: "Role response" });

export const permissionResponseSchema = z
	.object({
		id: z.string(),
		parentId: z.string().nullable(),
		name: z.string(),
		code: z.string(),
		type: z.number().int(),
		order: z.number().int(),
		status: z.number().int(),
		desc: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "PermissionResponse", title: "Permission response" });

export type MenuResponse = {
	id: string;
	parentId: string | null;
	name: string;
	code: string;
	type: number;
	path: string | null;
	icon: string | null;
	component: string | null;
	redirect: string | null;
	order: number;
	status: number;
	hidden: boolean;
	disabled: boolean;
	keepAlive: boolean;
	affix: boolean;
	externalLink: string | null;
	caption: string | null;
	info?: string | null;
	auth?: string[];
	desc?: string | null;
	createdAt: string;
	updatedAt: string;
	children?: MenuResponse[];
};

export const menuResponseSchema: z.ZodType<MenuResponse> = z
	.lazy(() =>
		z
			.object({
				id: z.string(),
				parentId: z.string().nullable(),
				name: z.string(),
				code: z.string(),
				type: z.number().int(),
				path: z.string().nullable(),
				icon: z.string().nullable(),
				component: z.string().nullable(),
				redirect: z.string().nullable(),
				order: z.number().int(),
				status: z.number().int(),
				hidden: z.boolean(),
				disabled: z.boolean(),
				keepAlive: z.boolean(),
				affix: z.boolean(),
				externalLink: z.string().nullable(),
				caption: z.string().nullable(),
				info: z.string().nullable().optional(),
				auth: z.array(z.string()).optional(),
				desc: z.string().nullable().optional(),
				createdAt: dateTimeStringSchema,
				updatedAt: dateTimeStringSchema,
				children: z.array(menuResponseSchema).optional(),
			})
			.strict(),
	)
	.meta({ id: "MenuResponse", title: "Menu response" });

export type CreateMenuInput = z.infer<typeof createMenuSchema>;
export type UpdateMenuInput = z.infer<typeof updateMenuSchema>;
export type CreateRoleInput = z.infer<typeof createRoleSchema>;
export type UpdateRoleInput = z.infer<typeof updateRoleSchema>;
export type RoleAccessInput = z.infer<typeof roleAccessSchema>;
export type RoleAccessResponse = z.infer<typeof roleAccessResponseSchema>;
export type CreatePermissionInput = z.infer<typeof createPermissionSchema>;
export type UpdatePermissionInput = z.infer<typeof updatePermissionSchema>;
export type RoleResponse = z.infer<typeof roleResponseSchema>;
export type PermissionResponse = z.infer<typeof permissionResponseSchema>;
