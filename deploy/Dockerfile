# docker build -f deploy/Dockerfile --build-arg VERSION=1.0.0 -t taskpro:dev .
FROM --platform=$BUILDPLATFORM node:26.15.1-alpine3.25@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY design /src/design
COPY web ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS program
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY server ./server
COPY --from=web /src/web/dist ./server/internal/webapp/built
ARG TARGETOS TARGETARCH VERSION=dev
# timetzdata: the last image has no list of time zones.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -tags timetzdata \
    -ldflags "-X github.com/KevinPanchal2444/taskpro/server/internal/app.version=$VERSION" -o /taskpro ./server/cmd/taskpro

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
# Without versions, because Alpine keeps only the newest build of each package. The upgrade closes holes that are older
# than the image above.
RUN apk upgrade --no-cache \
 && apk add --no-cache postgresql18-client postgresql19-client \
 && install -d -o 10001 -g 10001 -m 700 /data/files /data/tls
COPY --from=program /taskpro /usr/local/bin/taskpro
# `taskpro init` writes into the folder that is mounted here, and is refused if there is none.
WORKDIR /out
USER 10001:10001
ENTRYPOINT ["taskpro"]
