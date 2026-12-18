import { z } from "zod";
import {
	dateTimeStringSchema,
	nullableSnowflakeIdSchema,
	optionalEmailSchema,
	optionalStringSchema,
	orderSchema,
	statusSchema,
} from "./common.ts";

export const createDepartmentSchema = z
	.object({
		parentId: nullableSnowflakeIdSchema,
		name: z.string().min(1, "Name is required").max(100),
		code: z.string().min(1, "Code is required").max(50),
		leader: optionalStringSchema(50),
		phone: optionalStringSchema(20),
		email: optionalEmailSchema,
		order: orderSchema.default(0),
		status: statusSchema.default(1),
		desc: optionalStringSchema(),
	})
	.meta({ id: "CreateDepartmentRequest", title: "Create department request" });

export const updateDepartmentSchema = createDepartmentSchema
	.partial()
	.meta({ id: "UpdateDepartmentRequest", title: "Update department request" });

export const createPositionSchema = z
	.object({
		name: z.string().min(1, "Name is required").max(100),
		code: z.string().min(1, "Code is required").max(50),
		order: orderSchema.default(0),
		status: statusSchema.default(1),
		desc: optionalStringSchema(),
	})
	.meta({ id: "CreatePositionRequest", title: "Create position request" });

export const updatePositionSchema = createPositionSchema
	.partial()
	.meta({ id: "UpdatePositionRequest", title: "Update position request" });

export type DepartmentResponse = {
	id: string;
	parentId: string | null;
	name: string;
	code: string;
	leader: string | null;
	phone: string | null;
	email: string | null;
	order: number;
	status: number;
	desc: string | null;
	createdAt: string;
	updatedAt: string;
	children?: DepartmentResponse[];
};

export const departmentResponseSchema: z.ZodType<DepartmentResponse> = z
	.lazy(() =>
		z
			.object({
				id: z.string(),
				parentId: z.string().nullable(),
				name: z.string(),
				code: z.string(),
				leader: z.string().nullable(),
				phone: z.string().nullable(),
				email: z.string().nullable(),
				order: z.number().int(),
				status: z.number().int(),
				desc: z.string().nullable(),
				createdAt: dateTimeStringSchema,
				updatedAt: dateTimeStringSchema,
				children: z.array(departmentResponseSchema).optional(),
			})
			.strict(),
	)
	.meta({ id: "DepartmentResponse", title: "Department response" });

export const positionResponseSchema = z
	.object({
		id: z.string(),
		name: z.string(),
		code: z.string(),
		order: z.number().int(),
		status: z.number().int(),
		desc: z.string().nullable(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "PositionResponse", title: "Position response" });

export type CreateDepartmentInput = z.infer<typeof createDepartmentSchema>;
export type UpdateDepartmentInput = z.infer<typeof updateDepartmentSchema>;
export type CreatePositionInput = z.infer<typeof createPositionSchema>;
export type UpdatePositionInput = z.infer<typeof updatePositionSchema>;
export type PositionResponse = z.infer<typeof positionResponseSchema>;
