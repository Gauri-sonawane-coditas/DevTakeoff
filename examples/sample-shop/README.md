# sample-shop

A tiny Go microservices project used by DevTakeoff's tests and hosted demo.
It only uses the Go standard library, so every service runs with `go run .`.

| Service | Dir | Port env | Other env |
|---|---|---|---|
| api-gateway | `services/api-gateway` | `GATEWAY_PORT` (8080) | `ORDERS_URL` |
| orders | `services/orders` | `ORDERS_PORT` (8081) | `DATABASE_URL`, `REDIS_URL` |
| notifier | `services/notifier` | `NOTIFIER_PORT` (8082) | `SMTP_HOST`, `SMTP_PASSWORD` (secret), `KAFKA_BROKERS`, `DEBUG` |

Every service serves `GET /health`. The services do not actually connect to
Postgres/Redis/Kafka; `docker-compose.yml` declares them so DevTakeoff can
suggest dependencies.
