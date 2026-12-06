# UniChat

Chat distribuido por salas para Sistemas Distribuidos (FIET, Universidad del Cauca).

El navegador entra por HAProxy. Hay dos API gateways y, detrás, Consul reparte entre las réplicas. Redis lleva los mensajes en tiempo real entre las instancias del chat. RabbitMQ guarda el historial y dispara los webhooks.

```
navegador
   │  HTTP y WebSocket
   ▼
HAProxy :8080                         estadísticas :8404/stats
   │  round robin
   ├── gateway-1
   └── gateway-2
         │  Consul :8500
         ├── ms-usuarios (usuarios-1, usuarios-2) → db-usuarios
         ├── ms-salas                            → db-salas
         ├── ms-historial                        → db-historial
         └── chat-server (chat-1, chat-2, chat-3)
                │                         │
                ▼                         ▼
              Redis                  RabbitMQ
           pub/sub y TTL          exchange chat.events
                                      ├── q.historial        → ms-historial
                                      └── q.notificaciones   → worker
                                            ├── Bot API de Telegram
                                            ├── POST /webhook del sistema externo
                                            └── q.notificaciones.dlq
```

Sigue dos piezas vistas en clase: el taller de balanceo (HAProxy, dos gateways, Consul, round robin y cabeceras `X-Gateway` / `X-Instance`) y el chat grupal (Redis, clave con TTL, RabbitMQ y un worker que llama a Telegram).

## Cómo levantarlo

Hace falta Docker con Compose v2.

```bash
docker compose up -d --build --wait
```

Abre http://localhost:8080

| Qué | Dónde |
|---|---|
| Aplicación | http://localhost:8080 |
| Estadísticas de HAProxy | http://localhost:8404/stats |
| Consul | http://localhost:8500 |
| RabbitMQ (usuario `unichat`, clave `unichat`) | http://localhost:15672 |
| Sistema externo | http://localhost:8090 |

Para apagarlo: `docker compose down`. Con `docker compose down -v` también se borran las bases y las colas.

## Telegram

Sin token el chat, el historial y el sistema externo funcionan igual. El worker deja en el log que no llamó a la Bot API.

1. Crea un bot con BotFather y un grupo donde el bot sea miembro.
2. Copia `.env.example` a `.env` y completa `TELEGRAM_TOKEN` y `TELEGRAM_CHAT_ID`.
3. Recrea el worker: `docker compose up -d --force-recreate worker-notificaciones`

Las salas nuevas avisan a Telegram. En la sala se puede apagar con la casilla «Avisar a Telegram».

## Qué responde el gateway

| Ruta | Servicio |
|---|---|
| `POST /api/usuarios`, `GET /api/usuarios/{nombre}` | ms-usuarios |
| `GET /api/usuarios/instancia` | nombre de la réplica, para ver el balanceo |
| `/api/salas/**` | ms-salas |
| `/api/historial/**` | ms-historial |
| `/ws?usuario=Ana` | chat-server |

Un nombre repetido responde **409**. El historial de una sala es `GET /api/historial/salas/{id}?pagina=1&tamano=50`: la página 1 son los últimos 50 mensajes.

## Redis y RabbitMQ

| Pieza | Nombre |
|---|---|
| Canal de mensajes | `chat:sala:{id}` |
| Presencia | `presence:{usuario}` = id de la instancia, TTL 30 s. El cliente la renueva cada 10 s |
| Escribiendo | `typing:{sala}:{usuario}` = `1`, TTL 3 s, como máximo una escritura por segundo |
| Exchange | `chat.events` (fanout, durable) |
| Colas | `q.historial`, `q.notificaciones` y `q.notificaciones.dlq` |

Redis es un contenedor aparte. La dirección llega por `REDIS_ADDR`.

El worker confirma cada mensaje a mano. Si está detenido, la cola los guarda y los procesa al volver. Si un webhook falla, reintenta con espera creciente (500 ms, 1 s, 2 s, 4 s). Al agotar los intentos, RabbitMQ mueve el mensaje a la DLQ. El sistema externo no guarda dos veces el mismo `eventId`.

## Guion para la sustentación

1. **Dos instancias.** Entra con dos nombres en dos ventanas. En «En línea» cada uno muestra su `chat-N`. Manda un mensaje: llega en menos de un segundo y la burbuja dice la instancia de origen. En otra terminal: `docker compose logs -f chat-1 chat-2 chat-3`.
2. **Presencia.** Cierra una pestaña. En máximo 30 s ese nombre sale de la lista. `docker exec redis redis-cli TTL presence:Ana` devuelve un número entre 0 y 30.
3. **Escribiendo.** Teclea sin enviar. La otra ventana muestra «está escribiendo…» y se apaga solo. `docker exec redis redis-cli TTL typing:1:Ana` es como máximo 3.
4. **Historial.** Recarga la sala: aparecen los últimos mensajes. «Cargar mensajes anteriores» pide la página siguiente.
5. **Webhooks.** El mensaje sale en el grupo de Telegram y en http://localhost:8090 con su `eventId`. Enviar el mismo `eventId` otra vez no duplica la fila. El botón «Fallar los próximos 2 webhooks» obliga al worker a reintentar; si se agotan, el mensaje queda en `q.notificaciones.dlq` (RabbitMQ → Queues).
6. **Worker caído.** `docker stop worker-notificaciones`, envía mensajes, `docker start worker-notificaciones`. Los que esperaban en la cola se entregan.
7. **HAProxy.** Abre http://localhost:8404/stats y lanza peticiones (el botón de la vista, o recarga). Las sesiones se reparten entre `gateway-1` y `gateway-2`. `docker stop gateway-1`: en las estadísticas queda DOWN y http://localhost:8080 sigue abriendo.
8. **Balanceo interno.** El botón «Lanzar 8 peticiones a ms-usuarios» muestra `gateway` y `usuarios-1` / `usuarios-2`. `docker stop usuarios-1`: las peticiones siguen respondiendo `usuarios-2`. Para devolverla: `docker start usuarios-1`.
9. **Caída del chat.** `docker stop chat-1`. La ventana que estaba ahí dice que reconecta y vuelve a otra instancia sin perder la sala.

## Pruebas

Unitarias, sin levantar la red:

```bash
docker run --rm -v "%cd%":/src -w /src golang:1.23-alpine go test ./...
```

En Linux o macOS cambia `"%cd%"` por `"$PWD"`.

Contra el compose ya levantado:

```bash
docker run --rm --network unichat-red -v "%cd%":/src -w /src -e INTEGRACION=1 golang:1.23-alpine go test ./pruebas -count=1 -timeout 120s
```

Esa prueba registra dos usuarios, comprueba el 409, ve réplicas distintas, cruza un mensaje entre dos instancias, mira los TTL de Redis y espera el historial y el webhook.

## Cómo está organizado el código

Cada microservicio repite las capas del taller: `controlador` → `fachada` → `repositorio`, y la fachada no conoce SQL ni HTTP. Consul se usa por su API HTTP, con blocking queries y round robin, igual que en el ejemplo de balanceo.

| Carpeta | Rol |
|---|---|
| `gateway` | Rutas, balanceo y la vista |
| `ms-usuarios`, `ms-salas`, `ms-historial` | Un servicio, una base PostgreSQL |
| `chat-server` | WebSocket, Redis y publicación en RabbitMQ |
| `worker` | Telegram, webhook, reintentos y DLQ |
| `sistema-externo` | Recibe `POST /webhook` y descarta `eventId` repetidos |
| `interno` | HTTP, Consul, PostgreSQL, el evento y la topología de RabbitMQ |

Los tres PostgreSQL (`db-usuarios`, `db-salas`, `db-historial`) no comparten tablas. Cada uno es la base de un solo microservicio, como pide el cuadro de contenedores del enunciado.
