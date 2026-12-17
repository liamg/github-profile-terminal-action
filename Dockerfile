FROM golang:1.23 AS build

WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /bin/action .

FROM alpine:3.20
RUN apk add --no-cache git ca-certificates
COPY --from=build /bin/action /bin/action
ENTRYPOINT ["/bin/action"]
