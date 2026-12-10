FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY index.html vite.config.js nginx.conf ./
COPY public/ ./public/
COPY src/ ./src/
ARG VITE_API_ORIGIN=https://apicloudvpn.c6x.dev
ARG VITE_BUILD_SHA
RUN node -e 'const origin = process.env.VITE_API_ORIGIN; const url = new URL(origin); if (url.protocol !== "https:" || url.origin !== origin) throw new Error("VITE_API_ORIGIN doit être une origine HTTPS sans / final")' \
    && npm run build \
    && sed "s|__API_ORIGIN__|$VITE_API_ORIGIN|g" nginx.conf > /nginx.conf

FROM nginx:alpine
COPY --from=build /app/dist/ /usr/share/nginx/html/
COPY --from=build /nginx.conf /etc/nginx/conf.d/default.conf
