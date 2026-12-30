# Build from the repo root:
#   docker build -f nextjs-go-routes/Dockerfile -t nextjs-go-routes .

FROM golang:1.26.2-trixie AS bench
WORKDIR /src
COPY go.mod go.sum ./
COPY nextjs-go-routes/*.go nextjs-go-routes/
RUN CGO_ENABLED=0 go build -o /bench ./nextjs-go-routes

FROM node:26.12.1-trixie AS web
# next build compiles the Go routes, so it needs the Go toolchain.
COPY --from=bench /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}" NEXT_TELEMETRY_DISABLED=1
WORKDIR /web
COPY nextjs-go-routes/web/package.json nextjs-go-routes/web/package-lock.json ./
RUN npm ci
COPY nextjs-go-routes/web/go.mod nextjs-go-routes/web/go.sum ./
RUN go mod download
COPY nextjs-go-routes/web/ ./
RUN npm run build

FROM node:26.12.1-trixie-slim
ENV NEXT_TELEMETRY_DISABLED=1
WORKDIR /app
# The benchmark starts each server in its own container.
COPY --from=docker:29-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=bench /bench /usr/local/bin/bench
COPY --from=web /web nextjs-go-routes/web
CMD ["bench", "-docker", "nextjs-go-routes"]
