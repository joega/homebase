FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/homebase . \
    && mkdir -p /out/storage && chmod 700 /out/storage

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/homebase /app/homebase
COPY --from=build --chown=65532:65532 /out/storage /app/storage
COPY --from=build /src/public /app/public
USER 65532:65532
EXPOSE 8000
ENTRYPOINT ["/app/homebase"]
