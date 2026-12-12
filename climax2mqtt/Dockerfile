# BUILD_FROM is passed in by the Home Assistant Supervisor from build.yaml
# (per architecture), so the Go version is set in one place. The default only
# applies to a plain `docker build` outside Home Assistant.
ARG BUILD_FROM=golang:1.26-alpine
FROM ${BUILD_FROM} AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO off gives a static binary that runs on the plain alpine runtime image
# regardless of which libc the build image used.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/climax2mqtt

FROM alpine:3.22
# tzdata: time.LoadLocation("Europe/Stockholm") in the device history parser.
RUN apk add --no-cache tzdata
ENV GOMEMLIMIT=32MiB
ENV GOGC=50
COPY --from=build /bin/climax2mqtt /bin/climax2mqtt
# No WORKDIR on purpose: the app reads data/options.json relative to "/",
# which is where the Supervisor mounts /data/options.json.
ENTRYPOINT ["/bin/climax2mqtt"]
