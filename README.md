# Chat service

Данное приложение является одним из сервисов приложения [iChat](https://github.com/kkonst40/iChat) и запускается через него.

## Потребление событий SSO

Сервис читает топик `user-events` (группа `iapp-consumer-group`). Описание
контракта событий и JSON-схема лежат в корне проекта:
[`docs/user-events.md`](../docs/user-events.md) и
[`docs/user-events.schema.json`](../docs/user-events.schema.json). Это
описательные файлы; структуры для разбора сообщений живут локально в
`internal/service/eventbus` и должны обновляться вместе с документацией.

- `LOGIN_UPDATE` обновляет Redis-кэш логинов (`user_login:<user_id>`);
- `SESSION_INVALIDATION` пока только логируется (обработка появится отдельно).

Некорректные сообщения (битый JSON, неизвестная версия схемы/тип, неверный
payload) классифицируются как poison message: ошибка логируется, offset
коммитится, чтобы сообщение не блокировало партицию. Временные ошибки
(например, недоступен Redis) не коммитятся и могут быть перечитаны после
рестарта.

## Интеграционные тесты

Тесты на `testcontainers-go` поднимают реальные Postgres, Kafka и Redis и
проверяют:

- работу репозиториев на применённых миграциях;
- чтение `LOGIN_UPDATE` из Kafka и обновление Redis-кэша;
- пропуск poison-сообщений без остановки consumer-а;
- продолжение обработки после `SESSION_INVALIDATION`.

Нужен запущенный Docker (Docker Desktop / Docker Engine):

```bash
go test -tags=integration -count=1 ./internal/integration
```

По умолчанию тесты с тегом `integration` не запускаются и Docker не нужен.
Первый запуск дольше — testcontainers скачивает образы
`postgres:17-alpine`, `redis:8-alpine` и
`confluentinc/confluent-local:7.5.0`.
