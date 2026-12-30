FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY relay ./relay
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /pocket-relay ./relay/cmd/pocket-relay

FROM scratch
COPY --from=build /pocket-relay /pocket-relay
USER 65532:65532
ENTRYPOINT ["/pocket-relay"]
