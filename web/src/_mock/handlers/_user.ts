import { faker } from "@faker-js/faker/locale/en";
import { HttpResponse, http } from "msw";
import { type MenuResponse } from "#/contracts/access";
import {
	type AuthResponse,
	type CurrentUserProfile,
	type CurrentUserWithAccess,
	currentUserQuerySchema,
	requestPasswordResetCodeSchema,
	resetPasswordByEmailSchema,
} from "#/contracts/account";
import { UserApi } from "@/api/services/userService";
import { GLOBAL_CONFIG } from "@/global-config";
import { ResultStatus } from "@/types/enum";
import { convertFlatToTree } from "@/utils/tree";
import { DB_MENU, DB_PERMISSION, DB_ROLE, DB_ROLE_PERMISSION, DB_USER, DB_USER_ROLE } from "../assets_backup";

const userList = http.get("/api/user", async () => {
	return HttpResponse.json(
		Array.from({ length: 10 }).map(() => ({
			fullname: faker.person.fullName(),
			email: faker.internet.email(),
			avatar: faker.image.avatarGitHub(),
			address: faker.location.streetAddress(),
		})),
		{
			status: 200,
		},
	);
});

const ok = (data: unknown) => HttpResponse.json({ status: ResultStatus.SUCCESS, message: "", data });
const managedUsers = DB_USER.map((user, index) => {
	const { password: _password, ...safeUser } = user;
	return ({
	...safeUser, nickname: user.username, phone: "", gender: 0, status: 1,
	createdAt: new Date(2026, 0, index + 1).toISOString(), updatedAt: new Date().toISOString(),
	allowedActions: ["update", "delete", "resetPassword"],
});
});
const managedRoles = DB_ROLE.map((role, index) => ({
	...role, code: role.code.toLowerCase(), systemKey: index === 0 ? "super_admin" : null,
	status: 1, order: index, desc: null, createdAt: new Date().toISOString(), updatedAt: new Date().toISOString(),
	allowedActions: ["update", "delete", "assignAccess"],
}));
const managedPermissions = DB_PERMISSION.map((permission, index) => ({
	...permission, parentId: null, type: 2, order: index, status: 1, desc: null,
	createdAt: new Date().toISOString(), updatedAt: new Date().toISOString(),
}));

const authUrl = (path: UserApi) => `${GLOBAL_CONFIG.apiBaseUrl.replace(/\/+$/, "")}${path}`;
const mockTokenPrefix = "mock-access-";
// Mock accounts use this code to exercise the reset UI without sending email.
const mockResetCode = "123456";
const mockResetExpirations = new Map<string, number>();
const mockTimestamp = new Date().toISOString();
const mockMenu = convertFlatToTree(
	DB_MENU.map<MenuResponse>((item, index) => ({
		id: item.id,
		parentId: item.parentId || null,
		name: item.name,
		code: item.code,
		type: item.type,
		path: item.path ?? null,
		icon: typeof item.icon === "string" ? item.icon : null,
		component: item.component ?? null,
		redirect: null,
		order: item.order ?? index,
		status: item.status ?? 1,
		hidden: item.hidden ?? false,
		disabled: item.disabled ?? false,
		keepAlive: false,
		affix: false,
		externalLink: item.externalLink?.toString() ?? null,
		caption: item.caption ?? null,
		info: typeof item.info === "string" ? item.info : null,
		auth: item.auth,
		desc: item.desc,
		createdAt: item.createdAt ?? mockTimestamp,
		updatedAt: item.updatedAt ?? mockTimestamp,
	})),
);

const authError = (status: number, message: string) => HttpResponse.json({ status, message }, { status });
const auth = [
	http.post(authUrl(UserApi.SignIn), async ({ request }) => {
		const { username, password } = (await request.json()) as Record<string, string>;
		const user = DB_USER.find((item) => item.username === username && item.password === password);
		if (!user) return authError(401, "Incorrect username or password.");

		// Keep mock tokens usable across a full reload, which also restarts the worker handlers.
		return ok({ accessToken: `${mockTokenPrefix}${user.id}` } satisfies AuthResponse);
	}),
	http.get(authUrl(UserApi.Profile), ({ request }) => {
		const authorization = request.headers.get("Authorization");
		const user = managedUsers.find((item) => authorization === `Bearer ${mockTokenPrefix}${item.id}`);
		if (!user) return authError(401, "Unauthorized");

		const includeAccess = new URL(request.url).searchParams.getAll("includeAccess");
		const query = currentUserQuerySchema.safeParse({
			includeAccess: includeAccess.length > 1 ? includeAccess : includeAccess[0],
		});
		if (!query.success) return authError(400, "Invalid includeAccess query parameter");

		const profile = {
			id: user.id,
			username: user.username,
			email: user.email,
			avatar: user.avatar,
			nickname: user.nickname,
			phone: user.phone,
			gender: user.gender,
			status: user.status,
			createdAt: user.createdAt,
			updatedAt: user.updatedAt,
		} satisfies CurrentUserProfile;
		if (!query.data.includeAccess) return ok(profile);

		const roles = DB_ROLE.filter((role) =>
			DB_USER_ROLE.some((item) => item.userId === user.id && item.roleId === role.id),
		);
		const permissions = DB_PERMISSION.filter((permission) =>
			DB_ROLE_PERMISSION.some(
				(item) => item.permissionId === permission.id && roles.some((role) => role.id === item.roleId),
			),
		);
		return ok({ ...profile, roles, permissions, menu: mockMenu } satisfies CurrentUserWithAccess);
	}),
	http.post(authUrl(UserApi.Refresh), () => authError(401, "Missing refresh token")),
	http.post(authUrl(UserApi.Logout), () => ok(undefined)),
	http.post(authUrl(UserApi.RequestPasswordResetCode), async ({ request }) => {
		const parsed = requestPasswordResetCodeSchema.safeParse(await request.json());
		if (!parsed.success) return authError(400, "Invalid email");

		const { email } = parsed.data;
		if (DB_USER.some((user) => user.email === email)) {
			mockResetExpirations.set(email, Date.now() + 10 * 60 * 1000);
		}
		return ok(null);
	}),
	http.post(authUrl(UserApi.ResetPasswordByEmail), async ({ request }) => {
		const parsed = resetPasswordByEmailSchema.safeParse(await request.json());
		if (!parsed.success) return authError(400, "Invalid password reset request");

		const { email, verificationCode, password } = parsed.data;
		const user = DB_USER.find((item) => item.email === email);
		const expiration = mockResetExpirations.get(email) ?? 0;
		if (!user || verificationCode !== mockResetCode || expiration <= Date.now()) {
			return authError(400, "Invalid or expired verification code");
		}
		mockResetExpirations.delete(email);
		user.password = password;
		return ok(null);
	}),
];

const users = [
	http.get(`/api${UserApi.Users}`, () => ok({ list: managedUsers, total: managedUsers.length, page: 1, pageSize: 10 })),
	http.post(`/api${UserApi.Users}`, async ({ request }) => { const body = await request.json() as Record<string, unknown>; const { password: _password, ...safeUser } = body; const user = { ...safeUser, id: faker.string.numeric(18), status: 1, createdAt: new Date().toISOString(), updatedAt: new Date().toISOString(), allowedActions: ["update", "delete", "resetPassword"] }; managedUsers.push(user as never); return ok(user); }),
	http.put(`/api${UserApi.ChangePassword}`, () => ok(undefined)),
	http.put('/api/users/:id/password', () => ok(undefined)),
	http.put('/api/users/:id', async ({ params, request }) => { const user = managedUsers.find((item) => item.id === params.id); if (!user) return HttpResponse.json({ status: 404, message: 'Not found' }, { status: 404 }); Object.assign(user, await request.json()); return ok(user); }),
	http.delete('/api/users/:id', ({ params }) => { const index = managedUsers.findIndex((item) => item.id === params.id); if (index >= 0) managedUsers.splice(index, 1); return ok(undefined); }),
];

const roles = [
	http.get('/api/role', () => ok(managedRoles)),
	http.get('/api/role/:id/access', () => ok({ permissionIds: [], menuIds: [], assignablePermissionIds: managedPermissions.map((item) => item.id), assignableMenuIds: DB_MENU.map((item) => item.id) })),
	http.put('/api/role/:id/access', async ({ request }) => { const body = await request.json(); return ok({ ...body as object, assignablePermissionIds: managedPermissions.map((item) => item.id), assignableMenuIds: DB_MENU.map((item) => item.id) }); }),
	http.post('/api/role', async ({ request }) => { const role = { ...(await request.json() as object), id: faker.string.numeric(18), systemKey: null, createdAt: new Date().toISOString(), updatedAt: new Date().toISOString(), allowedActions: ["update", "delete", "assignAccess"] }; managedRoles.push(role as never); return ok(role); }),
	http.put('/api/role/:id', async ({ params, request }) => { const role = managedRoles.find((item) => item.id === params.id); if (role) Object.assign(role, await request.json()); return ok(role); }),
	http.delete('/api/role/:id', ({ params }) => { const index = managedRoles.findIndex((item) => item.id === params.id); if (index >= 0) managedRoles.splice(index, 1); return ok(undefined); }),
];

const permissions = [
	http.get('/api/permission', () => ok(managedPermissions)),
	http.post('/api/permission', async ({ request }) => ok({ ...(await request.json() as object), id: faker.string.numeric(18) })),
	http.put('/api/permission/:id', async ({ request }) => ok(await request.json())),
	http.delete('/api/permission/:id', () => ok(undefined)),
];

export { auth, userList, users, roles, permissions };
