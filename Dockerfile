# syntax=docker/dockerfile:1

# 阶段一：构建前端
FROM node:22-alpine AS web
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

# 阶段二：编译内嵌前端的单二进制
FROM golang:1.25-alpine AS server
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /app/dist ./webdist
RUN CGO_ENABLED=0 go build -tags embedweb -trimpath -ldflags "-s -w" -o /out/todo-sync .

# 阶段三：运行时（非 root，SQLite 数据放在 /data 卷）
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
  && adduser -D -H -u 10001 todo
WORKDIR /data
COPY --from=server /out/todo-sync /usr/local/bin/todo-sync
USER todo
ENV PORT=8080 \
    DB_PATH=/data/todo.db
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=3s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health || exit 1
ENTRYPOINT ["todo-sync"]
