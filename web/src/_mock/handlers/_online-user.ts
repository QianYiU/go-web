import { HttpResponse, http } from "msw";
import { ResultStatus } from "@/types/enum";

const users = Array.from({ length: 24 }, (_, index) => ({
	sessionId: `00000000-0000-4000-8000-${String(index + 1).padStart(12, "0")}`,
	userId: String(900_000_000_000_000_000n + BigInt(index)),
	username: `online-user-${index + 1}`,
	email: `online-user-${index + 1}@example.test`,
	ip: `192.0.2.${index + 1}`,
	loginTime: new Date(Date.UTC(2026, 0, 1, 0, 0, 24 - index)).toISOString(),
}));

const ok = (data: unknown) => HttpResponse.json({ status: ResultStatus.SUCCESS, message: "", data });

const onlineUsers = [
	http.get("/api/online-user/page", ({ request }) => {
		const url = new URL(request.url);
		const page = Math.max(1, Number(url.searchParams.get("page") ?? 1));
		const pageSize = Math.min(100, Math.max(1, Number(url.searchParams.get("pageSize") ?? 10)));
		const start = (page - 1) * pageSize;
		return ok({
			list: users.slice(start, start + pageSize),
			total: users.length,
			page,
			pageSize,
			totalPages: Math.ceil(users.length / pageSize),
		});
	}),
	http.delete("/api/online-user/:sessionId", ({ params }) => {
		const index = users.findIndex((user) => user.sessionId === params.sessionId);
		if (index >= 0) users.splice(index, 1);
		return ok({ message: "User has been kicked out" });
	}),
];

export { onlineUsers };
