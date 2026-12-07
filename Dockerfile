FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /whiptortsp .

FROM gcr.io/distroless/static-debian12
WORKDIR /app
COPY --from=build /whiptortsp /app/whiptortsp
COPY config.json /app/config.json
EXPOSE 8083 5541 8189/udp
ENTRYPOINT ["/app/whiptortsp"]
CMD ["-config", "/app/config.json"]
