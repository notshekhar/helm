FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /helm ./cmd/helm

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /helm /helm
# helm binds localhost by default. Inside a container, set
# HELM_API_ADDR=0.0.0.0:7300 (and keep the admin port off public networks).
EXPOSE 7300 7301
ENTRYPOINT ["/helm"]
CMD ["serve"]
