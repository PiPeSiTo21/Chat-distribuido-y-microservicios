# Una sola imagen con todos los binarios. docker-compose elige cuál ejecutar.
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY . .
RUN go mod tidy && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ \
      ./gateway ./ms-usuarios ./ms-salas ./ms-historial \
      ./chat-server ./worker ./sistema-externo

FROM alpine:3.20
COPY --from=build /out/ /app/
EXPOSE 8080
