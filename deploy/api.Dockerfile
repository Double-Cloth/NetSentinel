FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY engine/go.mod engine/go.mod
COPY backend/go.mod backend/go.sum backend/
RUN cd backend && go mod download
COPY engine/ engine/
COPY backend/ backend/
RUN cd backend && CGO_ENABLED=0 go build -trimpath -o /out/server ./cmd/server
RUN cd backend && CGO_ENABLED=0 go build -trimpath -o /out/volume ./cmd/volume

FROM debian:bookworm-slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN test -s /etc/ssl/certs/ca-certificates.crt
RUN groupadd --gid 10001 netsentinel \
    && useradd --uid 10001 --gid netsentinel --no-create-home netsentinel \
    && mkdir /app /data \
    && chown netsentinel:netsentinel /app /data
COPY --from=build /out/server /app/server
COPY --from=build /out/volume /app/volume
USER 10001:10001
WORKDIR /app
EXPOSE 8080
ENTRYPOINT ["/app/server"]
