import tailwindcss from "@tailwindcss/vite";
import { vanillaExtractPlugin } from "@vanilla-extract/vite-plugin";
import react from "@vitejs/plugin-react";
import { visualizer } from "rollup-plugin-visualizer";
import { defineConfig, loadEnv } from "vite";

export default defineConfig(({ mode }) => {
	const env = loadEnv(mode, process.cwd(), "");
	const base = env.VITE_APP_PUBLIC_PATH || "/";
	const apiProxyTarget = env.VITE_API_BASE_URL || "http://localhost:3000";
  const isProduction = mode === "production";
  const shouldAnalyzeBundle = env.VITE_ANALYZE === "true";
  const vendorChunkGroups = [
    {
      name: "vite-runtime",
      test: /vite[\\/]preload-helper/,
      priority: 100,
    },
    {
      name: "vendor-core",
      test: /node_modules[\\/](react|react-dom|react-router)[\\/]/,
      priority: 40,
    },
    {
      name: "vendor-ui",
      test: /node_modules[\\/](@ant-design[\\/]cssinjs|antd|styled-components)[\\/]/,
      priority: 30,
    },
    {
      name: "vendor-utils",
      test: /node_modules[\\/](axios|dayjs|i18next|zustand|@iconify[\\/]react)[\\/]/,
      priority: 20,
    },
    {
      name: "vendor-charts",
      test: /node_modules[\\/](apexcharts|react-apexcharts)[\\/]/,
      priority: 10,
    },
  ];

  return {
    base,
    plugins: [
      react(),
      vanillaExtractPlugin({
        identifiers: ({ debugId }) => `${debugId}`,
      }),
      tailwindcss(),

      isProduction &&
        visualizer({
          open: shouldAnalyzeBundle,
          gzipSize: true,
          brotliSize: true,
          template: "treemap",
        }),
    ].filter(Boolean),

    server: {
      open: true,
      host: true,
			proxy: {
				"/api": {
					target: apiProxyTarget,
          changeOrigin: true,
          // rewrite: (path) => path.replace(/^\/api/, ""),
          secure: false,
        },
      },
    },

    resolve: {
      tsconfigPaths: true,
    },

    build: {
      target: "esnext",
      modulePreload: { polyfill: false },
      minify: isProduction ? "oxc" : false,
      sourcemap: !isProduction,
      cssCodeSplit: true,
      chunkSizeWarningLimit: 1500,
      rolldownOptions: {
        output: {
          comments: false,
          minify: isProduction
            ? {
                compress: {
                  dropConsole: true,
                  dropDebugger: true,
                  target: "esnext",
                },
                mangle: true,
                codegen: true,
              }
            : false,
          codeSplitting: {
            groups: vendorChunkGroups,
          },
        },
      },
    },

    optimizeDeps: {
      include: ["react", "react-dom", "react-router", "antd", "axios", "dayjs"],
      exclude: ["@iconify/react"],
    },

    oxc: {},
  };
});
