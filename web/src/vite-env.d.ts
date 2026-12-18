/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Default route path for the application */
  readonly VITE_APP_DEFAULT_ROUTE: string;
  /** Public path for static assets */
  readonly VITE_APP_PUBLIC_PATH: string;
  /** Base URL for API endpoints */
  readonly VITE_API_PREFIX_URL: string;
  /** Legacy API base URL name kept for local env compatibility */
  readonly VITE_API_BASE_URL?: string;
  /** Routing mode: frontend routing or backend routing */
  readonly VITE_APP_ROUTER_MODE: "frontend" | "backend";
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
