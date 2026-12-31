# The landing page. Build it from the root of the repository, whose package.json it uses:
# docker build --file site/Dockerfile .
FROM node:22.23-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY site ./site
RUN npm run build:site

FROM caddy:2.11-alpine
COPY site/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /src/site/dist /srv
USER 10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/ || exit 1
