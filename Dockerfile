ARG VOICES_REVISION=6992629d6fdfcf57cbf19cae34e747a532a390f6

FROM alpine AS voices
ARG VOICES_REVISION
WORKDIR /voices
RUN apk add --no-cache curl \
        && \
    curl -fsSL "https://huggingface.co/rhasspy/piper-voices/resolve/${VOICES_REVISION}/voices.json" -o voices.json

FROM --platform=${BUILDOS}/${BUILDARCH} golang:alpine AS builder
WORKDIR /app
COPY go.* .
RUN go mod download
COPY *.go .
COPY static static

RUN GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOARM=${TARGETVARIANT} go build -trimpath -o gopipertts

FROM alpine AS piper
ARG TARGETARCH
ARG TARGETVARIANT
ARG BINARY_PIPER_VERSION='1.2.0'
RUN apk add --no-cache curl tar gzip \
    && mkdir /piper \
    && curl -L -s \
        "https://github.com/rhasspy/piper/releases/download/v${BINARY_PIPER_VERSION}/piper_${TARGETARCH}${TARGETVARIANT}.tar.gz" \
        | tar -zxvf - -C /piper


FROM debian:latest
ARG VOICES_REVISION
ARG TARGETARCH
ARG TARGETOS
ARG TARGETVARIANT
ENV VOICES_REVISION="${VOICES_REVISION}"
ENV VOICES_PATH="/voices"
ENV VOICES_JSON_PATH="/app/voices.json"
ENV PIPER_BINARY="/usr/share/piper/piper"
ENV PORT="8080"

HEALTHCHECK CMD curl http://localhost:${PORT}/api/healthcheck || exit 1

WORKDIR /app
VOLUME ["$VOICES_PATH"]

ENV GIN_MODE=release

RUN apt update && apt install -y --no-install-recommends \
    curl \
    ca-certificates \
    ffmpeg \
    && rm -rf /var/lib/apt/lists/*

COPY --from=piper /piper /usr/share
COPY --from=voices /voices/voices.json $VOICES_JSON_PATH
COPY --from=builder /app/gopipertts /app/gopipertts

CMD ["/app/gopipertts"]