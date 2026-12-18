import { z } from "zod";
import { menuResponseSchema } from "./access.ts";
import {
	accountEmailSchema,
	allowedActionSchema,
	createPaginatedResponseSchema,
	dateTimeStringSchema,
	nullableSnowflakeIdSchema,
	optionalAccountEmailSchema,
	optionalStringSchema,
	paginationSchema,
	relationItemSchema,
	statusSchema,
} from "./common.ts";

const usernameSchema = z
	.string()
	.min(3, "Username must be at least 3 characters")
	.max(50, "Username must not exceed 50 characters")
	.regex(/^[a-zA-Z0-9_-]+$/, "Username can only contain letters, numbers, underscores, and hyphens");

export const PASSWORD_MIN_LENGTH = 8;
export const PASSWORD_MAX_LENGTH = 100;

const blockedPasswords = new Set(
	[
		"00000000",
		"11111111",
		"111111111111111",
		"12345678",
		"123456789",
		"1234567890",
		"123456789012345",
		"1234567890123456",
		"1q2w3e4r",
		"1q2w3e4r5t",
		"abc12345",
		"aaaaaaaaaaaaaaaa",
		"admin123",
		"adminadminadmin",
		"baseball1",
		"changemechangeme",
		"correcthorsebatterystaple",
		"dragon123",
		"editor123!",
		"football",
		"iloveyou",
		"iloveyouiloveyou",
		"letmein1",
		"letmeinletmein",
		"monkey123",
		"mypassword123456",
		"p@ssw0rd",
		"passw0rd",
		"password",
		"password1",
		"password123",
		"passwordpassword",
		"password123456",
		"password123456789",
		"princess",
		"qwerty123",
		"qwertyuiop",
		"qwertyuiopasdfgh",
		"sunshine",
		"superadmin123!",
		"testpassword123!",
		"thisisapassword",
		"thisismypassword",
		"trustno1",
		"user123!",
		"welcome1",
		"welcome123456789",
		"zaq12wsx",
	].map((password) => password.normalize("NFC").toLowerCase()),
);

const passwordSchema = z.string().superRefine((password, ctx) => {
	const length = Array.from(password).length;
	if (length < PASSWORD_MIN_LENGTH) {
		ctx.addIssue({
			code: "custom",
			message: `Password must be at least ${PASSWORD_MIN_LENGTH} characters`,
		});
	}
	if (length > PASSWORD_MAX_LENGTH) {
		ctx.addIssue({
			code: "custom",
			message: `Password must not exceed ${PASSWORD_MAX_LENGTH} characters`,
		});
	}
	if (!/\p{L}/u.test(password) || !/\p{Nd}/u.test(password)) {
		ctx.addIssue({
			code: "custom",
			message: "Password must contain at least one letter and one digit",
		});
	}
	if (blockedPasswords.has(password.normalize("NFC").toLowerCase())) {
		ctx.addIssue({
			code: "custom",
			message: "Password is too common or has been compromised",
		});
	}
});

const existingPasswordSchema = z.string().min(1, "Password is required");

export const loginSchema = z
	.object({
		email: optionalAccountEmailSchema,
		username: usernameSchema.optional(),
		password: existingPasswordSchema,
		rememberMe: z.boolean().optional().default(true),
	})
	.superRefine((data, ctx) => {
		if (!data.email && !data.username) {
			ctx.addIssue({
				code: "custom",
				path: ["username"],
				message: "email or username is required",
			});
		}
	})
	.meta({ id: "LoginRequest", title: "Login request" });

export const registerSchema = z
	.object({
		email: accountEmailSchema,
		username: usernameSchema,
		password: passwordSchema,
	})
	.meta({ id: "RegisterRequest", title: "Registration request" });

export const createUserSchema = registerSchema.meta({
	id: "CreateUserRequest",
	title: "Create user request",
});
export const resetPasswordSchema = z
	.object({ password: passwordSchema })
	.strict()
	.meta({ id: "ResetPasswordRequest", title: "Reset user password" });
export const requestPasswordResetCodeSchema = z.object({ email: accountEmailSchema }).strict().meta({
	id: "RequestPasswordResetCode",
	title: "Request password reset code",
});
export const resetPasswordByEmailSchema = requestPasswordResetCodeSchema
	.extend({
		verificationCode: z
			.string()
			.trim()
			.regex(/^\d{6}$/, "Enter a six-digit verification code"),
		password: passwordSchema,
	})
	.meta({
		id: "ResetPasswordByEmailRequest",
		title: "Reset password by email",
	});
export const changePasswordSchema = resetPasswordSchema
	.extend({
		oldPassword: existingPasswordSchema,
	})
	.meta({ id: "ChangePasswordRequest", title: "Change own password" });

export const updateUserSchema = z
	.object({
		email: optionalAccountEmailSchema,
		username: usernameSchema.optional(),
		nickname: optionalStringSchema(50),
		phone: optionalStringSchema(),
		avatar: optionalStringSchema(500),
		gender: z.coerce.number().int().min(0).max(2).optional(),
		deptId: nullableSnowflakeIdSchema,
		status: statusSchema.optional(),
		remark: optionalStringSchema(),
	})
	.strict()
	.meta({ id: "UpdateUserRequest", title: "Update user request" });

export const updateProfileSchema = updateUserSchema
	.pick({
		email: true,
		username: true,
		nickname: true,
		phone: true,
		avatar: true,
		gender: true,
	})
	.meta({ id: "UpdateProfileRequest", title: "Update profile request" });

export const userResponseSchema = z
	.object({
		allowedActions: z.array(allowedActionSchema).optional(),
		id: z.string(),
		email: z.string().email(),
		username: z.string(),
		nickname: z.string().optional(),
		phone: z.string().optional(),
		avatar: z.string().optional(),
		gender: z.number().int(),
		deptId: z.string().optional(),
		roles: z.array(relationItemSchema).optional(),
		permissions: z.array(relationItemSchema).optional(),
		menu: z.array(menuResponseSchema).optional(),
		status: z.number().int(),
		remark: z.string().optional(),
		lastLoginAt: dateTimeStringSchema.optional(),
		lastLoginIp: z.string().optional(),
		createdAt: dateTimeStringSchema,
		updatedAt: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "UserResponse", title: "User response" });

export const currentUserQuerySchema = z.object({
	includeAccess: z
		.enum(["true", "false"])
		.default("false")
		.pipe(z.transform((value) => value === "true"))
		.describe("Include the current user's roles, permissions, and menu tree"),
});

export const currentUserProfileSchema = userResponseSchema
	.omit({ allowedActions: true, roles: true, permissions: true, menu: true })
	.meta({ id: "CurrentUserProfile", title: "Current user profile" });

export const currentUserWithAccessSchema = currentUserProfileSchema
	.extend({
		roles: z.array(relationItemSchema),
		permissions: z.array(relationItemSchema),
		menu: z.array(menuResponseSchema),
	})
	.meta({ id: "CurrentUserWithAccess", title: "Current user with access" });

export const currentUserResponseSchema = z.union([currentUserProfileSchema, currentUserWithAccessSchema]);

export const tokenSchema = z
	.object({
		accessToken: z.string(),
	})
	.strict()
	.meta({ id: "TokenResponse", title: "Access token response" });

export const authResponseSchema = tokenSchema.meta({
	id: "AuthResponse",
	title: "Authentication response",
});

export const onlineUserResponseSchema = z
	.object({
		sessionId: z.string(),
		userId: z.string(),
		username: z.string(),
		email: z.string(),
		ip: z.string().optional(),
		loginTime: dateTimeStringSchema,
	})
	.strict()
	.meta({ id: "OnlineUserResponse", title: "Online user response" });

export const onlineUserPageQuerySchema = paginationSchema
	.pick({ page: true, pageSize: true })
	.meta({ id: "OnlineUserPageQuery", title: "Online user page query" });

export const onlineUserPageResponseSchema = createPaginatedResponseSchema(onlineUserResponseSchema).meta({
	id: "OnlineUserPageResponse",
	title: "Online user page response",
});

export type LoginInput = z.infer<typeof loginSchema>;
export type ResetPasswordInput = z.infer<typeof resetPasswordSchema>;
export type RequestPasswordResetCodeInput = z.infer<typeof requestPasswordResetCodeSchema>;
export type ResetPasswordByEmailInput = z.infer<typeof resetPasswordByEmailSchema>;
export type ChangePasswordInput = z.infer<typeof changePasswordSchema>;
export type RegisterInput = z.infer<typeof registerSchema>;
export type CreateUserInput = z.infer<typeof createUserSchema>;
export type UpdateUserInput = z.infer<typeof updateUserSchema>;
export type UpdateProfileInput = z.infer<typeof updateProfileSchema>;
export type OnlineUserPageQuery = z.infer<typeof onlineUserPageQuerySchema>;
export type UserResponse = z.infer<typeof userResponseSchema>;
export type CurrentUserQuery = z.infer<typeof currentUserQuerySchema>;
export type CurrentUserProfile = z.infer<typeof currentUserProfileSchema>;
export type CurrentUserWithAccess = z.infer<typeof currentUserWithAccessSchema>;
export type CurrentUserResponse = z.infer<typeof currentUserResponseSchema>;
export type TokenResponse = z.infer<typeof tokenSchema>;
export type AuthResponse = z.infer<typeof authResponseSchema>;
export type OnlineUserResponse = z.infer<typeof onlineUserResponseSchema>;
