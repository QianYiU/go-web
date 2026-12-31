// Run via make test-browser. The Go fixture owns the database, API and Worker.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";
import { createServer } from "vite";

assert.match(process.env.VITE_API_BASE_URL ?? "", /^http:\/\/127\.0\.0\.1:\d+$/, "Use make test-browser");
const server = await createServer({ server: { host: "127.0.0.1", port: 0, open: false }, logLevel: "error" });
const errors = [];
let browser;

async function login(username, password, destination = "/workbench") {
	const page = await browser.newPage({ baseURL: server.resolvedUrls.local[0], viewport: { width: 1440, height: 960 } });
	page.on("pageerror", (error) => errors.push(error.message));
	page.on("response", (response) => {
		const path = new URL(response.url()).pathname;
		if (
			path.startsWith("/api/") &&
			response.status() >= 400 &&
			!(path === "/api/auth/refresh" && response.status() === 401)
		) {
			errors.push(`${response.status()} ${path}`);
		}
	});
	await page.goto("/auth/login", { waitUntil: "domcontentloaded" });
	await page.locator("input[name=username]").fill(username);
	await page.locator("input[name=password]").fill(password);
	await page.locator("form button[type=submit]").click();
	await page.waitForURL(`**${destination}`, { waitUntil: "domcontentloaded" });
	return page;
}

const button = (page, name) => page.getByRole("button", { name, exact: true });
const row = (page, name) => page.locator("tr").filter({ hasText: name });
const navigate = (page, path) => page.goto(path, { waitUntil: "domcontentloaded" });

async function dashboard(page) {
	await page.locator(".apexcharts-canvas svg").first().waitFor();
	const context = page.context();
	const refresh = (await context.cookies()).find((cookie) => cookie.name === "refreshToken");
	assert(refresh?.httpOnly);
	await context.clearCookies({ name: "accessToken" });
	const [response] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith("/api/auth/refresh")),
		navigate(page, "/analysis"),
	]);
	assert.equal(response.status(), 200);
	await page.locator(".apexcharts-canvas svg").first().waitFor();
	const rotated = (await context.cookies()).find((cookie) => cookie.name === "refreshToken");
	assert(rotated?.httpOnly && rotated.value !== refresh.value);
	console.log("PASS dashboard charts and refresh rotation");
}

async function schedule(page) {
	await navigate(page, "/monitor/scheduled-task");
	await button(page, "Create task").click();
	const dialog = page.getByRole("dialog");
	await dialog.locator("input[name=name]").fill("Browser health check");
	await dialog.locator(".ant-select").first().click();
	await dialog.locator(".ant-select-item-option").filter({ hasText: "system.health-check" }).click();
	await button(dialog, "Preview schedule").click();
	await dialog.getByText("Next five runs").waitFor();
	await button(dialog, "Save task").click();
	const task = row(page, "Browser health check");
	const [response] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith("/run") && r.request().method() === "POST"),
		task.getByTitle("Run now").click(),
	]);
	assert.equal(response.status(), 202);
	assert.match(response.request().headers()["idempotency-key"], /^[0-9a-f-]{36}$/);
	await task.getByTitle("View history").click();
	await row(page, "Browser health check").getByText("Success", { exact: true }).waitFor();
	console.log("PASS schedule preview, manual run and Worker result");
}

async function moveToRoot(page, kind, parent) {
	await navigate(page, `/management/system/${kind}`);
	await button(page, "New").click();
	const dialog = page.getByRole("dialog");
	await dialog.locator(".ant-select").click();
	await dialog.locator(".ant-select-tree-title").filter({ hasText: parent }).first().click();
	const name = `Browser ${kind}`;
	await dialog.locator("input[name=name]").fill(name);
	await dialog.locator("input[name=code]").fill(`browser_${kind}`);
	if (kind === "menu") {
		await dialog.locator("input[name=path]").fill("/browser-analysis");
		await dialog.locator("input[name=component]").fill("/pages/dashboard/analysis");
	}
	const [created] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith(`/api/${kind}`) && r.request().method() === "POST"),
		button(dialog, "Save").click(),
	]);
	const { data } = await created.json();
	assert(data.parentId);
	await dialog.waitFor({ state: "hidden" });
	const child = row(page, name);
	const parentRow = row(page, parent).first();
	const expand = parentRow.locator(".ant-table-row-expand-icon-collapsed");
	if (await expand.isVisible()) await expand.click();
	await child.getByRole("button", { name: `Edit ${kind}` }).click();
	await dialog.locator(".ant-select").hover();
	await dialog.locator(".ant-select-clear").click();
	const [updated] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith(`/api/${kind}/${data.id}`) && r.request().method() === "PUT"),
		button(dialog, "Save").click(),
	]);
	assert.equal(updated.request().postDataJSON().parentId, null);
	assert.equal((await updated.json()).data.parentId, null);
	await page.reload({ waitUntil: "domcontentloaded" });
	await child.waitFor();
	assert.match(await child.getAttribute("class"), /ant-table-row-level-0/);
	console.log(`PASS ${kind} moved to root`);
}

async function menuMoveConflict(page) {
	await navigate(page, "/management/system/menu");
	const dashboard = row(page, "Dashboard").first();
	const id = await dashboard.getAttribute("data-row-key");
	await button(dashboard, "Edit menu").click();
	const dialog = page.getByRole("dialog");
	await dialog.locator(".ant-select").click();
	await dialog
		.locator(".ant-select-tree-title")
		.filter({ hasText: /^用户$/ })
		.click();
	const path = `/api/menu/${id}`;
	const [response] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith(path) && r.request().method() === "PUT"),
		button(dialog, "Save").click(),
	]);
	assert.equal(response.status(), 409);
	assert.equal(errors.pop(), `409 ${path}`);
	await page.getByText(/部分角色尚未获授目标父级菜单，请先调整角色授权后再移动/).waitFor();
	await button(dialog, "Cancel").click();
	await page.reload({ waitUntil: "domcontentloaded" });
	assert.match(await dashboard.getAttribute("class"), /ant-table-row-level-0/);
	console.log("PASS menu move conflict keeps the original tree and shows the grant warning");
}

async function roleAccess(page) {
	await navigate(page, "/management/system/role");
	const [access, menus] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith("/access") && r.request().method() === "GET"),
		page.waitForResponse((r) => r.url().endsWith("/api/menu/all")),
		button(row(page, "editor"), "Manage role access").click(),
	]);
	const before = (await access.json()).data;
	const dashboard = (await menus.json()).data.find((group) => group.code === "dashboard");
	const removed = new Set([dashboard.id, ...dashboard.children.map((child) => child.id)]);
	const dialog = page.getByRole("dialog");
	const node = (code) => dialog.locator(".ant-tree-treenode").filter({ hasText: `(${code})` });
	await node("dashboard").locator(".ant-tree-switcher").click();
	for (const code of ["workbench", "analysis", "dashboard"]) {
		await node(code).locator(".ant-tree-checkbox-checked:not(.ant-tree-checkbox-disabled)").click();
	}
	const [saved] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith("/access") && r.request().method() === "PUT"),
		button(dialog, "Save").click(),
	]);
	const after = (await saved.json()).data;
	assert.deepEqual(after.permissionIds, before.permissionIds);
	assert.deepEqual(
		after.menuIds,
		before.menuIds.filter((id) => !removed.has(id)),
	);
	const editor = await login("editor", "Editor123!", "/notice");
	await button(editor, "New").waitFor();
	console.log("PASS role update preserves unrelated grants and uses the first accessible page");
}

async function readOnlyUser() {
	const page = await login("user", "User123!");
	await page.getByRole("button", { name: "Account menu" }).click();
	await page.getByText("Logout", { exact: true }).waitFor();
	assert.equal(await page.locator('[role=menuitem][href^="/management/user/"]').count(), 0);
	await navigate(page, "/notice");
	await page.locator("tbody tr[data-row-key]").first().waitFor();
	for (const name of ["New", "Edit notice", "Delete notice"]) assert.equal(await button(page, name).count(), 0);
	await button(page, "Account menu").click();
	await page.getByText("Logout", { exact: true }).click();
	await page.waitForURL("**/auth/login");
	assert(!(await page.context().cookies()).some((cookie) => ["accessToken", "refreshToken"].includes(cookie.name)));
	console.log("PASS restricted navigation, read-only notices and logout");
}

async function newAccount(page) {
	await navigate(page, "/management/system/user");
	await button(page, "New").click();
	const dialog = page.getByRole("dialog");
	await dialog.locator("input[name=username]").fill("browser_member");
	await dialog.locator("input[name=email]").fill("member@example.org");
	await dialog.locator("input[name=password]").fill("Browser9-Test");
	assert.equal(await dialog.locator("input[name=nickname]").count(), 0);
	await button(dialog, "Save").click();
	const member = row(page, "member@example.org");
	await button(member, "Edit user").click();
	await dialog.locator("input[name=nickname]").fill("Browser member");
	await button(dialog, "Save").click();
	await member.getByText("Browser member").waitFor();
	const fresh = await login("browser_member", "Browser9-Test");
	await fresh.getByText(/No pages have been assigned/).waitFor();
	assert.equal(await fresh.locator('a[href="/notice"]').count(), 0);
	console.log("PASS user creation, editing and first login without grants");
}

async function privateImageCompatibility(page, url, size) {
	// Hold the second download until the browser has dispatched the XHR.
	let requests = 0;
	await page.route(
		url,
		async (route) => {
			if (++requests === 2) await page.evaluate(() => window.dispatchEvent(new Event("cancel-private-image")));
			await route.continue();
		},
		{ times: 2 },
	);
	const result = await page.evaluate(async (url) => {
		const { default: files, privateFileDownloadPath } = await import("/src/api/services/fileService.ts");
		const path = privateFileDownloadPath(url);
		const original = AbortSignal.any;
		try {
			AbortSignal.any = undefined;
			const owner = new AbortController();
			const blob = await files.loadPrivateImage(path, owner.signal);
			window.addEventListener("cancel-private-image", () => owner.abort(), { once: true });
			const request = files.loadPrivateImage(path, owner.signal);
			const canceled = (promise) =>
				promise.then(
					() => false,
					(err) => err.code === "ERR_CANCELED",
				);
			return [blob.size, await canceled(request), await canceled(files.loadPrivateImage(path, owner.signal))];
		} finally {
			AbortSignal.any = original;
		}
	}, url);
	assert.equal(requests, 2);
	assert.deepEqual(result, [size, true, true]);
	console.log("PASS private image download and cancellation without AbortSignal.any");
}

async function accountSettings(page) {
	await navigate(page, "/management/user/account");
	const avatar = await readFile("src/assets/images/avatars/avatar-1.png");
	await page.locator("input[type=file]").setInputFiles({ name: "avatar.png", mimeType: "image/png", buffer: avatar });
	await page.locator('main img[src^="data:image/png"]').first().waitFor();
	await button(page, "Save Changes").click();
	await page.locator('main img[src^="blob:"]').first().waitFor();
	const [download] = await Promise.all([
		page.waitForResponse((r) => r.url().includes("/api/file/download/")),
		page.reload({ waitUntil: "domcontentloaded" }),
	]);
	assert(download.request().headers().authorization?.startsWith("Bearer "));
	assert(avatar.equals(await download.body()));
	await privateImageCompatibility(page, download.url(), avatar.length);
	await page.getByRole("tab", { name: "Security" }).click();
	await page.locator("input[name=oldPassword]").fill("SuperAdmin123!");
	await page.locator("input[name=newPassword]").fill("Browser9-Changed");
	await page.locator("input[name=confirmPassword]").fill("Browser9-Changed");
	await button(page, "Save Changes").click();
	await page.waitForURL("**/auth/login");
	assert(!(await page.context().cookies()).some((cookie) => ["accessToken", "refreshToken"].includes(cookie.name)));
	console.log("PASS private avatar, password change and sign-out");
}

try {
	await server.listen();
	browser = await chromium.launch(
		process.env.GO_WEB_CHROME ? { executablePath: process.env.GO_WEB_CHROME } : { channel: "chrome" },
	);
	const page = await login("super_admin", "SuperAdmin123!");
	await dashboard(page);
	await schedule(page);
	await menuMoveConflict(page);
	await roleAccess(page);
	await moveToRoot(page, "department", "总公司");
	await moveToRoot(page, "menu", "Dashboard");
	await newAccount(page);
	await readOnlyUser();
	await accountSettings(page);
	assert.deepEqual(errors, []);
} finally {
	await browser?.close();
	await server.close();
}
