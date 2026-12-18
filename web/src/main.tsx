const useMock = import.meta.env.VITE_APP_USE_MOCK === "true";
const sessionRestorePromise = useMock
	? Promise.resolve(false)
	: import("./auth/session").then(({ restoreSession }) => restoreSession());
const applicationModulePromise = import("./bootstrap");

const [{ bootstrapApplication }] = await Promise.all([applicationModulePromise, sessionRestorePromise]);
await bootstrapApplication({ useMock });
