# syntax=docker/dockerfile:1.7

FROM node:24-bookworm-slim AS builder

ENV PNPM_HOME="/pnpm"
ENV PATH="$PNPM_HOME:$PATH"

ARG VITE_API_PREFIX_URL=/api
ARG VITE_APP_PUBLIC_PATH=/
ARG VITE_APP_ROUTER_MODE=backend

ENV VITE_API_PREFIX_URL=$VITE_API_PREFIX_URL
ENV VITE_APP_PUBLIC_PATH=$VITE_APP_PUBLIC_PATH
ENV VITE_APP_ROUTER_MODE=$VITE_APP_ROUTER_MODE

WORKDIR /app

RUN corepack enable && corepack prepare pnpm@10.8.0 --activate

COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile

COPY index.html tsconfig.json vite.config.ts tailwind.config.ts ./
COPY public ./public
COPY src ./src
RUN pnpm run build

FROM nginx:1.27-alpine AS runner

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=builder /app/dist /usr/share/nginx/html

EXPOSE 80

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1/ >/dev/null || exit 1

CMD ["nginx", "-g", "daemon off;"]
