FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go generate ./web
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/shakerauth . && mkdir /out/data

FROM scratch
COPY --from=build /out/shakerauth /shakerauth
COPY --from=build --chown=65532:65532 --chmod=700 /out/data /data
USER 65532:65532
ENV SHAKER_DATA=/data SHAKER_LISTEN=:8080
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/shakerauth", "health"]
ENTRYPOINT ["/shakerauth"]
