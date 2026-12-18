import { z } from "zod";
import { createPaginatedResponseSchema, dateTimeStringSchema, paginationSchema } from "./common.ts";

export const UPLOAD_LIMITS = {
	maxFileSize: 1024 * 1024 * 1024,
	maxSupportedFileSize: 2147483647,
	chunkSize: 8 * 1024 * 1024,
	maxChunkSize: 20 * 1024 * 1024,
	simpleMaxBytes: 10 * 1024 * 1024,
	maxActiveSessions: 10,
	sessionTtlSeconds: 86400,
} as const;

export const fileHashSchema = z
	.string()
	.regex(/^[a-fA-F0-9]{64}$/, "fileHash must be a SHA-256 hex digest")
	.transform((value) => value.toLowerCase())
	.meta({ title: "SHA-256 file hash" });

export const uploadIdSchema = z
	.uuid()
	.transform((value) => value.toLowerCase())
	.meta({ title: "Canonical upload session UUID" });

export const checkFileSchema = z
	.object({
		fileHash: fileHashSchema,
		fileName: z.string().min(1).max(255),
		fileSize: z.number().int().positive().max(UPLOAD_LIMITS.maxSupportedFileSize),
		uploadId: uploadIdSchema.optional(),
	})
	.meta({ id: "CheckFileRequest", title: "Chunked upload check request" });

export const uploadChunkSchema = z
	.object({
		uploadId: uploadIdSchema,
		chunkIndex: z.coerce.number().int().min(0),
	})
	.strict()
	.meta({ id: "UploadChunkRequest", title: "Chunk upload request" });

export const mergeChunksSchema = z
	.object({
		uploadId: uploadIdSchema,
	})
	.strict()
	.meta({ id: "MergeChunksRequest", title: "Merge uploaded chunks request" });

export const fileResponseSchema = z
	.object({
		id: z.string(),
		originalName: z.string(),
		fileName: z.string(),
		fileHash: z.string().nullable().optional(),
		mimeType: z.string(),
		size: z.number().int(),
		url: z.string(),
		uploadBy: z.string().nullable().optional(),
		createdAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "FileResponse", title: "File response" });

// Reserved for the file module's explicit /file/page endpoint.
export const filePageQuerySchema = paginationSchema
	.pick({ page: true, pageSize: true })
	.meta({ id: "FilePageQuery", title: "File page query" });

export const checkFileResponseSchema = z
	.object({
		needUpload: z.boolean(),
		uploadId: z.uuid().optional(),
		chunkSize: z.number().int().positive().optional(),
		chunkTotal: z.number().int().positive().optional(),
		expiresAt: dateTimeStringSchema.optional(),
		url: z.string().optional(),
		uploadedChunks: z.array(z.number().int().nonnegative()),
		file: fileResponseSchema.partial().optional(),
	})
	.strict()
	.meta({ id: "CheckFileResponse", title: "Chunked upload check response" });

export const uploadChunkResponseSchema = z
	.object({
		uploaded: z.boolean(),
		chunkIndex: z.number().int().nonnegative(),
	})
	.strict()
	.meta({ id: "UploadChunkResponse", title: "Chunk upload response" });

export const filePageResponseSchema = createPaginatedResponseSchema(fileResponseSchema).meta({
	id: "FilePageResponse",
	title: "File page response",
});

export type FilePageQuery = z.infer<typeof filePageQuerySchema>;
export type CheckFileInput = z.infer<typeof checkFileSchema>;
export type UploadChunkInput = z.infer<typeof uploadChunkSchema>;
export type MergeChunksInput = z.infer<typeof mergeChunksSchema>;
export type FileResponse = z.infer<typeof fileResponseSchema>;
export type CheckFileResponse = z.infer<typeof checkFileResponseSchema>;
export type UploadChunkResponse = z.infer<typeof uploadChunkResponseSchema>;
