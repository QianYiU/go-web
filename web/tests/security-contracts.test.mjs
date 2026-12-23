import assert from "node:assert/strict";
import { test } from "node:test";
import { roleAccessSchema, updateMenuSchema } from "../src/types/contracts/access.ts";
import {
	changePasswordSchema,
	createUserSchema,
	loginSchema,
	registerSchema,
	resetPasswordByEmailSchema,
	resetPasswordSchema,
	updateUserSchema,
} from "../src/types/contracts/account.ts";
import { normalizeAccountEmail, nullableSnowflakeIdSchema, snowflakeIdSchema } from "../src/types/contracts/common.ts";
import { createDepartmentSchema, updateDepartmentSchema } from "../src/types/contracts/organization.ts";
import { scheduledTaskRunListQuerySchema } from "../src/types/contracts/scheduled-task.ts";
import { createSysConfigSchema, updateSysConfigSchema } from "../src/types/contracts/settings.ts";

test("account email identity is canonical without changing contact-email rules", () => {
	assert.equal(normalizeAccountEmail("  Admin@Example.Test  "), "admin@example.test");
	assert.equal(
		loginSchema.parse({
			email: " Admin@Example.Test ",
			password: "old-password",
		}).email,
		"admin@example.test",
	);
	assert.equal(updateUserSchema.parse({ email: " Admin@Example.Test " }).email, "admin@example.test");
	assert.equal(
		createDepartmentSchema.parse({
			name: "Test",
			code: "test",
			email: "Admin@Example.Test",
		}).email,
		"Admin@Example.Test",
	);
	assert.throws(() => normalizeAccountEmail("not-an-email"));
});

test("Snowflake inputs accept only bounded positive decimal string IDs", () => {
	for (const value of ["1", "0001", "9223372036854775807"]) {
		assert.equal(snowflakeIdSchema.parse(value), value);
	}
	for (const value of [
		"",
		"0",
		"000",
		"-1",
		"+1",
		"1.2",
		"1e3",
		"0x10",
		" 1",
		"1 ",
		"１２",
		"abc",
		"9223372036854775808",
		"1".repeat(20),
		1,
		null,
	]) {
		assert.equal(snowflakeIdSchema.safeParse(value).success, false, String(value));
		assert.equal(roleAccessSchema.safeParse({ permissionIds: [value], menuIds: [] }).success, false);
		assert.equal(scheduledTaskRunListQuerySchema.safeParse({ taskId: value }).success, false);
	}
	assert.equal(nullableSnowflakeIdSchema.parse(null), null);
	assert.equal(nullableSnowflakeIdSchema.parse(""), undefined);
});

test("tree updates distinguish removing the parent from leaving it unchanged", () => {
	for (const schema of [updateMenuSchema, updateDepartmentSchema]) {
		const transmittedParent = (input) => JSON.parse(JSON.stringify(schema.parse(input))).parentId;
		assert.equal(transmittedParent({}), undefined);
		assert.equal(transmittedParent({ parentId: "" }), undefined);
		assert.equal(transmittedParent({ parentId: null }), null);
		assert.equal(transmittedParent({ parentId: "9223372036854775807" }), "9223372036854775807");
	}
});

test("old passwords share login validation without applying new-password policy", () => {
	const oldPassword = "😀".repeat(100);
	const password = `Ab1${"😀".repeat(97)}`;
	assert.equal(
		registerSchema.safeParse({
			username: "unicode_user",
			email: "unicode@example.test",
			password,
		}).success,
		true,
	);
	assert.equal(loginSchema.safeParse({ username: "unicode_user", password: oldPassword }).success, true);
	assert.equal(
		changePasswordSchema.safeParse({
			oldPassword,
			password: "New secure password 3!",
		}).success,
		true,
	);
	assert.equal(changePasswordSchema.safeParse({ oldPassword: "password", password }).success, true);
	assert.equal(changePasswordSchema.safeParse({ oldPassword: "", password }).success, false);
	assert.equal(
		registerSchema.safeParse({
			username: "unicode_user",
			email: "unicode@example.test",
			password: `${password}😀`,
		}).success,
		false,
	);
	assert.equal(
		changePasswordSchema.parse({
			oldPassword: " old password ",
			password: " new valid password 2 ",
		}).password,
		" new valid password 2 ",
	);
});

test("all new password inputs require a letter and a digit", () => {
	const email = "sample@example.test";
	for (const [password, valid] of [
		["onlyletters", false],
		["942763015!", false],
		["password123", false],
		["a passphrase 4", true],
	]) {
		const registration = { email, username: "sample_user", password };
		assert.equal(registerSchema.safeParse(registration).success, valid);
		assert.equal(createUserSchema.safeParse(registration).success, valid);
		assert.equal(resetPasswordSchema.safeParse({ password }).success, valid);
		assert.equal(
			resetPasswordByEmailSchema.safeParse({
				email,
				verificationCode: "012345",
				password,
			}).success,
			valid,
		);
		assert.equal(changePasswordSchema.safeParse({ oldPassword: "old", password }).success, valid);
	}
});

test("system configuration inputs strip protected flags from legacy clients", () => {
	for (const isBuiltIn of [true, false, "false", "true", 1, null]) {
		const created = createSysConfigSchema.parse({
			name: "Custom",
			key: "custom",
			value: "value",
			isBuiltIn,
		});
		assert.equal(Object.hasOwn(created, "isBuiltIn"), false);
		assert.equal(Object.hasOwn(updateSysConfigSchema.parse({ isBuiltIn }), "isBuiltIn"), false);
	}
});
