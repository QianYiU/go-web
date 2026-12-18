import assert from "node:assert/strict";
import { test } from "node:test";
import { checkFileSchema, mergeChunksSchema, uploadChunkSchema, uploadIdSchema } from "../src/types/contracts/file.ts";

const canonicalId = "aabbccdd-1122-4344-8566-aabbccddeeff";
const uppercaseId = canonicalId.toUpperCase();

test("all upload inputs share one canonical session identity", () => {
	assert.equal(uploadIdSchema.parse(uppercaseId), canonicalId);
	for (const [schema, fields] of [
		[checkFileSchema, { fileHash: "a".repeat(64), fileName: "test.txt", fileSize: 4 }],
		[uploadChunkSchema, { chunkIndex: 0 }],
		[mergeChunksSchema, {}],
	]) {
		assert.equal(schema.parse({ ...fields, uploadId: uppercaseId }).uploadId, canonicalId);
	}
});

test("upload session IDs reject invalid UUIDs and path fragments", () => {
	for (const id of ["", "../session", `${canonicalId}/0`, ` ${canonicalId}`, "not-a-uuid"]) {
		assert.equal(uploadIdSchema.safeParse(id).success, false);
	}
});
