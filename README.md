# Chat service

Данное приложение является одним из сервисов приложения [iChat](https://github.com/kkonst40/iChat) и запускается через него.

## Бизнес-правила (P0-инкремент)

- В групповом чате всегда остаётся хотя бы один `owner`. Последний `owner` не может выйти: ответ `409 Conflict` с `OWNER_MUST_TRANSFER`. Сначала назначьте другого `owner`.
- Добавлять участников может только `admin`/`owner` и только в групповой чат. Лимиты: 100 участников в чате и 50 добавляемых за один запрос.
- Выход из личного чата через `DELETE /chatusers/{chatId}/{userId}` запрещён (`409 Conflict`): личный чат удаляется целиком через `DELETE /chats/{chatId}`. Это временное безопасное поведение до продуктового решения.

## Testing

```bash
# Быстрые unit-тесты
go test ./...

# Unit-тесты с race detector
go test -race -count=1 ./...

# Покрытие
go test -coverprofile=coverage.out -coverpkg=./... ./...

# Integration-тесты (будут добавлены позже)
# go test -tags=integration ./...
```

Для будущих integration-тестов добавлен `docker-compose.test.yml` с Postgres 17, Redis 8 и Kafka в KRaft-режиме. Переменные подключения — в `.env.test.example`.
