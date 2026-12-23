import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync, readdirSync } from "node:fs";
import { createRequire } from "node:module";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { currentUserResponseSchema, tokenSchema } from "../../../web/src/types/contracts/account.ts";
import { createSuccessResponseSchema, snowflakeIdSchema } from "../../../web/src/types/contracts/common.ts";
import { healthErrorResponseSchema } from "../../../web/src/types/contracts/health.ts";
import { scheduledTaskRunResponseSchema } from "../../../web/src/types/contracts/scheduled-task.ts";

const ts = createRequire(new URL("../../../web/package.json", import.meta.url))("typescript");
const document = JSON.parse(readFileSync(new URL("../../openapi/document.json", import.meta.url), "utf8"));
const services = new URL("../../../web/src/api/services/", import.meta.url);
const methods = new Set(["get", "post", "put", "delete", "patch"]);

function endpoints(file) {
	const ast = ts.createSourceFile(file, readFileSync(new URL(file, services), "utf8"), ts.ScriptTarget.Latest, true);
	const literals = new Map();
	const calls = [];
	function visit(node) {
		if (ts.isVariableDeclaration(node) && node.initializer && ts.isStringLiteral(node.initializer)) {
			literals.set(node.name.getText(ast), node.initializer.text);
		}
		if (ts.isEnumDeclaration(node)) {
			for (const member of node.members) {
				if (member.initializer && ts.isStringLiteral(member.initializer)) {
					literals.set(`${node.name.text}.${member.name.getText(ast)}`, member.initializer.text);
				}
			}
		}
		if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) &&
				node.expression.expression.getText(ast) === "apiClient" && methods.has(node.expression.name.text)) {
			const config = node.arguments[0];
			assert.ok(config && ts.isObjectLiteralExpression(config), `${file}: expected an API request config`);
			const url = config.properties.find((p) => p.name?.getText(ast) === "url");
			assert.ok(url && ts.isPropertyAssignment(url), `${file}: missing an API URL`);
			const value = url.initializer;
			let path = ts.isStringLiteral(value) ? value.text : literals.get(value.getText(ast));
			if (ts.isTemplateExpression(value)) {
				path = value.head.text + value.templateSpans.map(({ expression, literal }) =>
					(literals.get(expression.getText(ast)) ?? "{param}") + literal.text).join("");
			}
			// This URL comes from privateFileDownloadPath after its same-origin and prefix checks.
			if (file === "fileService.ts" && value.getText(ast) === "downloadPath") path = "/file/download/{param}";
			assert.ok(path?.startsWith("/"), `${file}: unresolved API URL ${value.getText(ast)}`);
			calls.push({ method: node.expression.name.text, path });
		}
		ts.forEachChild(node, visit);
	}
	visit(ast);
	return calls;
}

const normalizeParams = (path) => path.replace(/{[^}]+}/g, "{param}");

test("the embedded document matches the route inventory and frontend Zod schemas", () => {
	const generator = fileURLToPath(new URL("../../openapi/generate.mjs", import.meta.url));
	execFileSync(process.execPath, [generator, "--check"]);
});

test("every frontend service call resolves to an active Go API operation", (t) => {
	const business = new Set();
	let total = 0;
	for (const file of readdirSync(services).filter((name) => name.endsWith("Service.ts"))) {
		for (const { method, path } of endpoints(file)) {
			const key = `${method.toUpperCase()} ${path}`;
			if (file === "demoService.ts") {
				assert.equal(key, "POST /user/tokenExpired");
				assert.equal(document.paths[path], undefined);
				continue;
			}
			const route = Object.keys(document.paths).find((candidate) => normalizeParams(candidate) === path);
			assert.ok(route, `${file}: missing OpenAPI route for ${key}`);
			assert.ok(document.paths[route][method] && !document.paths[route][method].deprecated, `${file}: missing active operation for ${key}`);
			business.add(key);
			total++;
		}
	}
	assert.ok(business.size >= 80);
	t.diagnostic(`${total} service calls mapped to ${business.size} distinct API operations`);
});

test("the document preserves the wire formats used by frontend authentication, menus, uploads and tasks", () => {
	const p = document.paths;
	const schemas = document.components.schemas;
	const data = (operation, status) => operation.responses[status].content["application/json"].schema.properties.data;
	const component = (name) => ({ $ref: `#/components/schemas/${name}` });
	const parameter = (operation, name) => operation.parameters.find((p) => p.name === name);

	const { type, in: location, name } = document.components.securitySchemes.refreshToken;
	assert.deepEqual({ type, location, name }, { type: "apiKey", location: "cookie", name: "refreshToken" });
	assert.deepEqual(p["/auth/refresh"].post.security, [{ refreshToken: [] }]);
	assert.ok(p["/auth/login"].post.responses[200].headers["Set-Cookie"]);
	assert.ok(p["/auth/refresh"].post.responses[200].headers["Set-Cookie"]);
	assert.deepEqual(schemas.TokenResponse.required, ["accessToken"]);
	assert.deepEqual(p["/auth/me"].get.parameters.map((p) => p.name), ["includeAccess"]);
	assert.deepEqual(parameter(p["/auth/me"].get, "includeAccess").schema.enum, ["true", "false"]);
	assert.deepEqual(data(p["/auth/me"].get, 200).anyOf, [component("CurrentUserProfile"), component("CurrentUserWithAccess")]);
	assert.deepEqual(schemas.CurrentUserWithAccess.properties.menu.items, component("MenuResponse"));
	assert.deepEqual(schemas.MenuResponse.properties.children.items, component("MenuResponse"));
	assert.deepEqual(schemas.DepartmentResponse.properties.children.items, component("DepartmentResponse"));
	assert.deepEqual(schemas.RoleAccess.properties.menuIds.items, component("SnowflakeId"));
	assert.deepEqual(data(p["/role/{id}/access"].put, 200), component("RoleAccessResponse"));
	assert.deepEqual(data(p["/sys-config/key/{key}"].get, 200), component("SysConfigResponse"));
	assert.equal(parameter(p["/online-user/page"].get, "pageSize").schema.maximum, 100);
	assert.deepEqual(data(p["/online-user/page"].get, 200), component("OnlineUserPageResponse"));

	for (const path of ["/file", "/online-user"]) {
		assert.equal(p[path].get.deprecated, true);
		assert.ok(p[path].get.responses[410]);
		assert.equal(p[path].get.responses[200], undefined);
	}
	assert.deepEqual(
		p["/file/download/{fileName}"].get.responses[200].content["application/octet-stream"].schema,
		{ type: "string", format: "binary" },
	);
	const chunk = p["/file/upload/chunk"].post.requestBody.content["multipart/form-data"].schema;
	assert.deepEqual(chunk.required, ["file", "uploadId", "chunkIndex"]);
	assert.equal(chunk.properties.file.format, "binary");
	assert.equal(chunk.properties.uploadId.format, "uuid");
	for (const status of [408, 413, 503]) assert.ok(p["/file/upload/chunk"].post.responses[status]);
	assert.equal(p["/scheduled-task/{id}/run"].post.requestBody, undefined);
	assert.equal(parameter(p["/scheduled-task/{id}/run"].post, "Idempotency-Key").required, true);
	assert.deepEqual(data(p["/scheduled-task/{id}/run"].post, 202), component("ScheduledTaskRunResponse"));
	assert.equal(parameter(p["/scheduled-task/{id}"].delete, "expectedVersion").required, true);
	assert.deepEqual(schemas.UpdateScheduledTaskRequest.required, ["expectedVersion"]);
	assert.equal(schemas.UpdateUserRequest.properties.password, undefined);
	assert.equal(schemas.UpdateProfileRequest.properties.password, undefined);
	const health503 = p["/health/readiness"].get.responses[503].content["application/json"].schema;
	assert.deepEqual(health503, component("HealthErrorResponse"));
	assert.ok(schemas.HealthErrorResponse.required.includes("data"));
});

test("frontend Zod accepts the documented dynamic and nullable response fields", () => {
	const id = "9223372036854775807";
	const now = "2026-12-19T07:00:00.123Z";
	const traceId = "contract-fixture-0123456789";
	const profile = {
		id, email: "user@example.test", username: "contract", gender: 0, status: 1, createdAt: now, updatedAt: now,
	};
	const wrap = (data) => ({ success: true, status: 0, message: "Success", data, timestamp: now, traceId });
	const profileEnvelope = createSuccessResponseSchema(currentUserResponseSchema);
	const profileWithAccess = { ...profile, roles: [], permissions: [], menu: [] };
	assert.deepEqual(profileEnvelope.parse(wrap(profile)), wrap(profile));
	assert.deepEqual(profileEnvelope.parse(wrap(profileWithAccess)), wrap(profileWithAccess));
	assert.equal(profileEnvelope.safeParse(wrap({ ...profile, id: Number(id) })).success, false);
	const wireSnowflake = new RegExp(document.components.schemas.SnowflakeId.pattern);
	for (const candidate of ["0001", "0000000000000000001", id, "0", "000", "9223372036854775808", "9999999999999999999", "-1", "12345678901234567890"]) {
		assert.equal(wireSnowflake.test(candidate), snowflakeIdSchema.safeParse(candidate).success, candidate);
	}
	const token = createSuccessResponseSchema(tokenSchema);
	assert.equal(token.safeParse(wrap({ accessToken: "fixture-token" })).success, true);
	assert.equal(token.safeParse(wrap({ accessToken: "fixture-token", refreshToken: "private" })).success, false);
	const snowflake = {
		status: "up", generatedTotal: 0, failures: {}, clockDriftMs: 0, remainingMs: 100,
		reservationsTotal: 0, reservationFailures: 0, reservationDurationMs: 0, lastErrorCode: null,
	};
	assert.equal(healthErrorResponseSchema.safeParse({
		success: false, status: -1, message: "Application dependencies are unavailable", timestamp: now, traceId,
		path: "/api/health/readiness", data: {
			status: "unhealthy", version: "0.0.1", uptime: 12, timestamp: now,
			services: { database: { status: "down", error: "Database unavailable" }, cache: { status: "up", responseTime: 1 }, snowflake },
		},
	}).success, true);
	assert.equal(scheduledTaskRunResponseSchema.safeParse({
		id, taskId: id, executionKey: "MANUAL:fixture", definitionVersion: 1, attemptCount: 0,
		taskName: "Cleanup", handlerKey: "example", parameters: {}, triggerType: "MANUAL", status: "QUEUED",
		scheduledAt: now, startedAt: null, finishedAt: null, durationMs: null, bullJobId: null, output: null,
		errorMessage: null, errorStack: null, skipReason: null, triggeredBy: id, createdAt: now,
	}).success, true);
});
