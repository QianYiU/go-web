// node server/openapi/generate.mjs [--check]
// The runtime embeds the generated document. This script is only for maintainers.
import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import * as access from "../../web/src/types/contracts/access.ts";
import * as account from "../../web/src/types/contracts/account.ts";
import * as common from "../../web/src/types/contracts/common.ts";
import * as file from "../../web/src/types/contracts/file.ts";
import * as health from "../../web/src/types/contracts/health.ts";
import * as log from "../../web/src/types/contracts/log.ts";
import * as organization from "../../web/src/types/contracts/organization.ts";
import * as scheduler from "../../web/src/types/contracts/scheduled-task.ts";
import * as settings from "../../web/src/types/contracts/settings.ts";

const { z } = createRequire(new URL("../../web/package.json", import.meta.url))("zod");
const contracts = { ...access, ...account, ...common, ...file, ...health, ...log, ...organization, ...scheduler, ...settings };
const componentPath = "#/components/schemas/";
const ref = (name) => ({ $ref: componentPath + name });
const array = (items) => ({ type: "array", items });
const json = (schema) => ({ "application/json": { schema } });
const components = {};
const paths = {};
const responseComponents = {};
const tags = new Set();
const cache = new Map();

function convert(schema, io) {
	const { $schema, $defs, ...root } = JSON.parse(
		JSON.stringify(z.toJSONSchema(schema, { io })).replaceAll("#/$defs/", componentPath),
	);
	for (const [name, definition] of Object.entries($defs ?? {})) {
		if (components[name] && JSON.stringify(components[name]) !== JSON.stringify(definition)) {
			throw new Error(`Conflicting schema for ${name}`);
		}
		components[name] = definition;
	}
	return root;
}

function contract(name, io) {
	if (!contracts[name]) throw new Error(`Unknown contract ${name}`);
	const key = `${io} ${name}`;
	if (!cache.has(key)) cache.set(key, convert(contracts[name], io));
	return cache.get(key);
}

function resolve(schema) {
	return schema.$ref ? components[schema.$ref.slice(componentPath.length)] : schema;
}

function responseData(name) {
	if (name.startsWith("page(")) {
		return convert(common.createPaginatedResponseSchema(contracts[name.slice(5, -1)]), "output");
	}
	if (name.endsWith(".array()")) return array(contract(name.slice(0, -8), "output"));
	return contract(name, "output");
}

const httpTimestamp = { type: "string", format: "date-time", pattern: "^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}\\.\\d{3}Z$" };
const trace = { type: "string", minLength: 1, maxLength: 128 };
const binary = { type: "string", format: "binary" };
const uuid = { type: "string", format: "uuid" };
const int32Max = 2_147_483_647;
const bodyProfiles = {
	"POST /auth/register": ref("CurrentUserWithAccess"),
	"POST /auth/signup": ref("CurrentUserWithAccess"),
	"PUT /auth/me": ref("CurrentUserWithAccess"),
	"POST /users": ref("CurrentUserProfile"),
	"PUT /users/{id}": ref("CurrentUserProfile"),
};
const response = (description, schema) => ({
	description,
	headers: { "X-Trace-Id": { description: "Request trace ID", schema: trace } },
	content: json(schema),
});
components.SuccessResponse = {
	type: "object",
	additionalProperties: false,
	required: ["success", "status", "message", "data", "timestamp", "traceId"],
	properties: { success: { const: true }, status: { const: 0 }, message: { const: "Success" }, data: {}, timestamp: httpTimestamp, traceId: trace },
};
const wrapped = (data) => ({ allOf: [ref("SuccessResponse")], properties: { data } });

const errors = {
	400: "Invalid request or field validation failed.",
	401: "Credentials are missing, invalid, expired, or revoked.",
	403: "The current actor or application policy does not permit this action.",
	404: "The resource was not found or is not visible to this actor.",
	408: "The request body or upload timed out.",
	409: "The request conflicts with existing data or its current version.",
	413: "The request body or file exceeds the permitted size.",
	415: "This operation expects Content-Type: application/json.",
	429: "The request rate exceeded the limit.",
	500: "An unexpected server error occurred.",
	503: "A required dependency or capacity is temporarily unavailable.",
};
function failure(status, description = errors[status], schema = ref("ErrorResponse")) {
	const result = response(description, schema);
	if (status === 429) {
		result.headers["Retry-After"] = { description: "Seconds until the request can be retried", schema: { type: "integer", minimum: 1 } };
	}
	return result;
}

function sharedFailure(status) {
	responseComponents[`HTTP${status}`] ??= failure(status);
	return { $ref: `#/components/responses/HTTP${status}` };
}

const octetStream = {
	description: "Authorized private file. The server returns the file's media type and attachment headers.",
	headers: {
		"X-Trace-Id": { schema: trace },
		"Content-Disposition": { schema: { type: "string" } },
		"Content-Length": { schema: { type: "integer", minimum: 0 } },
		"Cache-Control": { schema: { const: "private, no-store" } },
		"X-Content-Type-Options": { schema: { const: "nosniff" } },
	},
	content: { "application/octet-stream": { schema: binary }, "*/*": { schema: binary } },
};

const missing = new Set([
	"/auth/me", "/auth/password", "/dictionary/code/{code}", "/dictionary/item", "/sys-config/key/{key}", "/file/download/{fileName}",
	"/file/upload/check", "/file/upload/chunk", "/file/upload/merge",
]);
const conflict = new Set([
	"POST /auth/register", "POST /auth/signup", "PUT /auth/me", "POST /users", "PUT /users/{id}", "DELETE /users/{id}",
	"POST /dictionary/item", "PUT /dictionary/item/{id}", "POST /dictionary/type", "PUT /dictionary/type/{id}", "DELETE /dictionary/type/{id}",
	"POST /sys-config", "PUT /sys-config/{id}", "POST /role", "PUT /role/{id}", "DELETE /role/{id}", "PUT /role/{id}/access",
	"POST /permission", "PUT /permission/{id}", "DELETE /permission/{id}", "POST /menu", "PUT /menu/{id}", "DELETE /menu/{id}",
	"POST /department", "PUT /department/{id}", "POST /position", "PUT /position/{id}", "DELETE /position/{id}",
	"POST /file/upload/check", "POST /file/upload/chunk", "POST /file/upload/merge",
	"PUT /scheduled-task/{id}", "PUT /scheduled-task/{id}/status", "POST /scheduled-task/{id}/run", "DELETE /scheduled-task/{id}",
	"DELETE /scheduled-task-run/{id}",
]);
const cookies = {
	"POST /auth/login": "Sets the HTTP-only refreshToken cookie.",
	"POST /auth/refresh": "Rotates the HTTP-only refreshToken cookie. A rejected refresh clears it.",
	"POST /auth/logout": "Clears the HTTP-only refreshToken cookie.",
	"PUT /auth/password": "Clears the HTTP-only refreshToken cookie after revoking sessions.",
};
const summaries = {
	"GET /auth/me": "Get the current user profile",
	"PUT /auth/me": "Update the current user profile",
	"POST /auth/login": "Sign in",
	"POST /auth/logout": "Sign out",
	"POST /auth/refresh": "Refresh the access token",
	"POST /auth/register": "Register a user",
	"POST /auth/signup": "Register a user using the signup alias",
	"GET /file": "Retired unpaginated file list",
	"GET /online-user": "Retired unpaginated online-user list",
	"POST /scheduled-task/{id}/run": "Trigger a scheduled task manually",
	"GET /department": "Get the department tree",
	"GET /department/list": "Get the flat department list",
	"GET /menu": "Get the current user's menu tree",
	"GET /menu/all": "Get the complete menu tree",
};

const inventory = readFileSync(new URL("../test/contract/routes.csv", import.meta.url), "utf8").trim().split("\n").slice(1);
convert(account.currentUserWithAccessSchema, "output");
convert(common.errorResponseSchema, "output");
convert(health.healthErrorResponseSchema, "output");
contract("snowflakeIdSchema", "input");

for (const row of inventory) {
	const [, method, apiPath, access, request, status, result] = row.split(",");
	if (!apiPath?.startsWith("/api") || !method || !access || !request || !status || !result) {
		throw new Error(`Invalid inventory row: ${row}`);
	}
	if (apiPath === "/api") continue;
	const path = apiPath.slice("/api".length).replace(/:(\w+)/g, "{$1}");
	const key = `${method} ${path}`;
	if (paths[path]?.[method.toLowerCase()]) throw new Error(`Duplicate operation ${key}`);
	const tag = path.split("/")[1];
	tags.add(tag);
	const parameters = [...path.matchAll(/{(\w+)}/g)].map(([, name]) => ({
		in: "path",
		name,
		required: true,
		schema: name === "id" || name === "typeId" ? ref("SnowflakeId")
			: name === "sessionId" ? uuid
				: name === "fileName" ? { type: "string", minLength: 1, description: "One stored file name without slashes. The dot and dot-dot names are reserved." }
				: { type: "string", minLength: 1 },
	}));
	let requestBody;
	if (request.startsWith("?")) {
		const spec = resolve(contract(request.slice(1), "input"));
		for (const [name, schema] of Object.entries(spec.properties)) {
			let parameterSchema = { ...schema };
			if (name === "expectedVersion") parameterSchema.maximum = int32Max;
			if (name === "order" || name === "orderBy") {
				parameterSchema.description = "Accepted for compatibility. Results use descending creation time and ID.";
			}
			parameters.push({ in: "query", name, required: spec.required?.includes(name) ?? false, schema: parameterSchema });
		}
	} else if (request === "Idempotency-Key") {
		parameters.push({ in: "header", name: request, required: true, schema: uuid, description: "Stable UUID for retries of this manual execution." });
	} else if (request.startsWith("multipart:")) {
		const chunk = request.includes("+");
		const fields = chunk ? resolve(contract("uploadChunkSchema", "input")) : {};
		if (chunk) fields.properties.chunkIndex.maximum = int32Max;
		const schema = {
			type: "object",
			properties: { file: binary, ...fields.properties },
			required: ["file", ...(fields.required ?? [])],
			...(chunk ? { additionalProperties: false } : {}),
		};
		requestBody = { required: true, content: { "multipart/form-data": { schema } } };
	} else if (request.endsWith("Schema")) {
		requestBody = { required: true, content: json(contract(request, "input")) };
	}

	const permission = access.includes(":");
	const secured = access !== "public";
	const retired = result === "retired";
	const security = secured ? [{ bearerAuth: [] }] : [];
	if (key === "POST /auth/refresh") security.push({ refreshToken: [] });
	if (key === "POST /auth/logout") security.push({ refreshToken: [] }, { bearerAuth: [] }, {});

	const responses = { 500: sharedFailure(500) };
	if (tag !== "health") {
		responses[429] = sharedFailure(429);
		responses[503] = sharedFailure(503);
	}
	if (secured || path === "/auth/login" || path === "/auth/refresh") responses[401] = sharedFailure(401);
	if (permission || path === "/auth/register" || path === "/auth/signup") responses[403] = sharedFailure(403);
	if (requestBody || parameters.length) responses[400] = sharedFailure(400);
	if (path.includes("{id}") || missing.has(path)) responses[404] = sharedFailure(404);
	if (conflict.has(key)) responses[409] = sharedFailure(409);
	if (requestBody) {
		responses[408] = sharedFailure(408);
		responses[413] = sharedFailure(413);
		if (requestBody.content["application/json"]) responses[415] = sharedFailure(415);
	}
	if (path === "/health" || path === "/health/readiness") {
		responses[503] = failure(503, "A required dependency is down. The envelope includes its diagnostics.", ref("HealthErrorResponse"));
	}

	if (retired) {
		responses[status] = failure(status, `Retired. Use GET ${path}/page.`);
	} else if (result === "binary") {
		responses[status] = octetStream;
	} else {
		const data = bodyProfiles[key] ?? responseData(result);
		responses[status] = response({ 200: "Success", 201: "Created", 202: "Accepted" }[status], wrapped(data));
	}
	if (cookies[key]) {
		const setCookie = { description: cookies[key], schema: { type: "string" } };
		responses[status].headers["Set-Cookie"] = setCookie;
		if (path === "/auth/refresh") {
			responses[401] = failure(401);
			responses[401].headers["Set-Cookie"] = setCookie;
		}
	}

	(paths[path] ??= {})[method.toLowerCase()] = {
		operationId: `${method.toLowerCase()}_${path.slice(1).replace(/[^a-zA-Z0-9]+/g, "_").replace(/_$/, "")}`,
		summary: summaries[key] ?? key,
		tags: [tag],
		security,
		...(permission ? { "x-permissions": [access] } : {}),
		...(retired ? { deprecated: true } : {}),
		...(parameters.length ? { parameters } : {}),
		...(requestBody ? { requestBody } : {}),
		responses,
	};
}

// Zod refinements and the Go handlers supply constraints beyond scalar types.
for (const name of ["RegisterRequest", "ResetPasswordRequest", "ResetPasswordByEmailRequest", "ChangePasswordRequest"]) {
	Object.assign(components[name].properties.password, {
		minLength: account.PASSWORD_MIN_LENGTH,
		maxLength: account.PASSWORD_MAX_LENGTH,
		format: "password",
		description: "Use at least one Unicode letter and one decimal digit. Common or compromised passwords are rejected.",
	});
}
Object.assign(components.LoginRequest, {
	description: "Supply a nonempty email or a username.",
	anyOf: [{ required: ["email"], properties: { email: { minLength: 1 } } }, { required: ["username"] }],
});
components.LoginRequest.properties.email = {
	anyOf: [components.LoginRequest.properties.email, { const: "" }],
};
components.LoginRequest.properties.password.format = "password";
components.ChangePasswordRequest.properties.oldPassword.format = "password";
for (const name of ["UpdateScheduledTaskRequest", "UpdateScheduledTaskStatusRequest"]) {
	components[name].properties.expectedVersion.maximum = int32Max;
}
for (const name of ["UpdateProfileRequest", "UpdateUserRequest"]) {
	components[name].properties.phone.maxLength = 20;
	components[name].properties.email = {
		anyOf: [components[name].properties.email, { const: "" }],
		description: "Canonical account email. The server trims whitespace and lowercases it. An empty string leaves the email unchanged.",
	};
}
for (const name of ["RegisterRequest", "RequestPasswordResetCode", "ResetPasswordByEmailRequest"]) {
	components[name].properties.email.description = "Canonical account email. The server trims whitespace and lowercases it.";
}
const bigintMax = "9223372036854775807";
const belowLimit = [...bigintMax].flatMap((digit, index) => {
	if (digit === "0") return [];
	const smaller = digit === "1" ? "0" : `[0-${Number(digit) - 1}]`;
	return [`${bigintMax.slice(0, index)}${smaller}[0-9]{${bigintMax.length - index - 1}}`];
});
components.SnowflakeId.pattern = `^(?!0+$)(?:[0-9]{1,18}|${belowLimit.join("|")}|${bigintMax})$`;
const identityFields = new Set(["id", "parentId", "typeId", "deptId", "dictTypeId", "userId", "uploadBy", "createdBy", "updatedBy", "taskId", "triggeredBy"]);
for (const [name, spec] of Object.entries(components)) {
	if (!name.endsWith("Response") && !["CurrentUserProfile", "CurrentUserWithAccess", "RelationItem"].includes(name)) continue;
	for (const [field, property] of Object.entries(spec.properties ?? {})) {
		if (!identityFields.has(field) || property.type !== "string" && !property.type?.includes("string")) continue;
		const id = { ...ref("SnowflakeId"), pattern: "^[1-9]" };
		spec.properties[field] = property.type === "string" ? id : { anyOf: [id, { type: "null" }] };
	}
}
components.OnlineUserResponse.properties.sessionId = uuid;
for (const name of ["CreateDepartmentRequest", "UpdateDepartmentRequest"]) {
	components[name].properties.email = { anyOf: [{ ...components[name].properties.email, maxLength: 255 }, { const: "" }] };
}
components.CheckFileResponse.properties.file = ref("FileResponse");
components.CheckFileResponse.if = { properties: { needUpload: { const: true } } };
components.CheckFileResponse.then = { required: ["uploadId", "chunkSize", "chunkTotal", "expiresAt"] };
components.CheckFileResponse.else = { required: ["url", "file"] };

// Parent identifiers distinguish omitted, empty and null during partial updates.
for (const [name, spec] of Object.entries(components)) {
	if (!name.endsWith("Request") || !spec.properties) continue;
	if (name.startsWith("Update")) {
		for (const property of Object.values(spec.properties)) delete property.default;
	}
	for (const field of ["parentId", "deptId"]) {
		if (!spec.properties[field]) continue;
		spec.properties[field].anyOf.push({ const: "" });
		spec.properties[field].description = "Omit or pass an empty string to leave the relation unchanged. Pass null to clear it.";
	}
}
for (const field of Object.values(components.RoleAccess.properties)) {
	field.description = "Replaces the assignments of this kind. An omitted field defaults to an empty array.";
}
for (const name of ["CreateScheduledTaskRequest", "UpdateScheduledTaskRequest"]) {
	components[name].properties.parameters.description = "Handler-specific JSON object. Its encoded size must not exceed 16 KiB.";
}
components.ScheduledTaskRunResponse.properties.output.description = "Handler output as JSON, or null when unavailable.";
components.ScheduledTaskRunResponse.required = [...new Set([...components.ScheduledTaskRunResponse.required, "output"])];
for (const name of ["ErrorResponse", "HealthErrorResponse"]) {
	components[name].properties.timestamp = httpTimestamp;
	components[name].properties.traceId = trace;
}

const document = {
	openapi: "3.1.0",
	info: { title: "Go Web API", version: "0.0.1" },
	servers: [{ url: "/api" }],
	tags: [...tags].sort().map((name) => ({ name })),
	paths,
	components: {
		securitySchemes: {
			bearerAuth: { type: "http", scheme: "bearer", bearerFormat: "JWT" },
			refreshToken: {
				type: "apiKey", in: "cookie", name: "refreshToken",
				description: "HTTP-only SameSite=Lax cookie scoped to the server's auth endpoints. Production adds Secure.",
			},
		},
		responses: responseComponents,
		schemas: Object.fromEntries(Object.entries(components).sort(([a], [b]) => a.localeCompare(b, "en"))),
	},
};
const output = new URL("./document.json", import.meta.url);
const body = JSON.stringify(document, null, 2) + "\n";
if (process.argv.includes("--check")) {
	if (readFileSync(output, "utf8") !== body) throw new Error("OpenAPI document is stale. Run node server/openapi/generate.mjs.");
} else {
	writeFileSync(output, body);
}
