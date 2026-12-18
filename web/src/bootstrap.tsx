import "./global.css";
import "./theme/theme.css";
import "./locales/i18n";
import ReactDOM from "react-dom/client";
import { createBrowserRouter, Outlet, RouterProvider } from "react-router";
import App from "./App";
import { registerLocalIcons } from "./components/icon";
import { GLOBAL_CONFIG } from "./global-config";
import ErrorBoundary from "./routes/components/error-boundary";
import { urlJoin } from "./utils";

type BootstrapApplicationOptions = {
	useMock: boolean;
};

const startMockWorker = async () => {
	const { worker } = await import("./_mock");
	await worker.start({
		onUnhandledRequest: "bypass",
		serviceWorker: {
			url: urlJoin(GLOBAL_CONFIG.publicPath, "mockServiceWorker.js"),
		},
	});
};

export const bootstrapApplication = async ({ useMock }: BootstrapApplicationOptions) => {
	const routesPromise = import("./routes/sections");
	const mockWorkerPromise = useMock ? startMockWorker() : Promise.resolve();
	const localIconsPromise = registerLocalIcons();
	const [{ routesSection }] = await Promise.all([routesPromise, mockWorkerPromise, localIconsPromise]);

	const router = createBrowserRouter(
		[
			{
				Component: () => (
					<App>
						<Outlet />
					</App>
				),
				errorElement: <ErrorBoundary />,
				children: routesSection,
			},
		],
		{
			basename: GLOBAL_CONFIG.publicPath,
		},
	);

	const root = ReactDOM.createRoot(document.getElementById("root") as HTMLElement);
	root.render(<RouterProvider router={router} />);
};
