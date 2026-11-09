# Домашнее задание №9 по Go

**Группа:** BHEMBD-25  
**Студент:** Арсений Паниклов

Тема: «Основы многопоточности в Go».

Проект CashCraft из ДЗ №8 дополнен конкурентным расчётом отчёта по категориям,
распространением `context.Context` во все SQL-операции, heartbeat на
`time.Ticker` и общим таймаутом HTTP-запросов в Gateway.

## Структура

```text
homework-09/
├── gateway/
│   ├── cmd/gateway/          # запуск HTTP-сервера
│   └── internal/api/         # DTO, маршруты, middleware и обработчики
└── ledger/
    ├── ledger.go             # публичный фасад и фабрика OpenService
    ├── internal/domain/      # сущности, валидация и контракты репозиториев
    ├── internal/repository/
    │   ├── pg/               # PostgreSQL-репозитории
    │   └── redis/            # Redis-кэш
    ├── internal/service/     # конкурентный расчёт отчёта
    ├── internal/app/         # конфигурация и сборка зависимостей
    └── migrations/           # миграции Goose
```

Направление зависимостей: `Gateway → Service → Domain`. Реализации PostgreSQL
и Redis подключаются только в слое `app`, поэтому сервис не зависит от деталей
хранения данных.

## Инициализация

В `main` Gateway вызывается одна фабрика:

```go
application, closeFn, err := ledger.OpenService(ctx)
defer closeFn()
handler := api.NewHandler(application)
```

Фабрика читает настройки из окружения, создаёт подключения к PostgreSQL и
Redis, проверяет их через `Ping`, собирает репозитории и сервис и возвращает
функцию освобождения ресурсов. Gateway не импортирует `database/sql`, `pgx`
или пакеты репозиториев.

## Запуск

```powershell
docker compose up -d
$env:DATABASE_URL = 'postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable'
$env:REDIS_ADDR = 'localhost:6379'
goose -dir ./ledger/migrations postgres $env:DATABASE_URL up
go run ./gateway/cmd/gateway
```

Сервис будет доступен по адресу `http://localhost:8080`.

## HTTP API

- `POST /api/budgets` — создать или обновить бюджет;
- `GET /api/budgets` — получить бюджеты;
- `POST /api/transactions` — добавить расход с проверкой лимита;
- `GET /api/transactions` — получить расходы;
- `GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` — получить сводку.

## Конкурентный расчёт

Ledger получает список категорий из PostgreSQL и запускает для каждой категории
отдельную горутину. Завершение координируется через `sync.WaitGroup`, а
результаты собираются через буферизованный канал без конкурентной записи в
общую `map`. Все запросы выполняются через `QueryContext`/`ExecContext`.

Во время расчёта отдельная горутина выводит heartbeat каждые 400 мс. При
завершении расчёта или срабатывании `ctx.Done()` тикер останавливается, а
фоновая горутина завершается.

### Пример запроса и ответа

```http
GET /api/reports/summary?from=2026-11-01&to=2026-11-30
```

```json
[
  {"category": "еда", "total": 1234.56},
  {"category": "транспорт", "total": 789.00}
]
```

Некорректная дата или интервал возвращают `400 Bad Request`.

## Таймауты запросов

По умолчанию middleware ограничивает каждый API-запрос двумя секундами.
Значение меняется переменной окружения `REQUEST_TIMEOUT` в формате
`time.Duration`:

```powershell
$env:REQUEST_TIMEOUT = '50ms'
go run ./gateway/cmd/gateway
```

При превышении таймаута Gateway отменяет контекст, Ledger прекращает SQL-запросы
и горутины, а клиент получает `504 Gateway Timeout`:

```json
{"error":"request timed out"}
```

Для обычной работы следует вернуть `2s` или удалить переменную окружения.

## Проверка

```powershell
go test ./ledger/... ./gateway/...
go test -race ./ledger/... ./gateway/...
go vet ./ledger/... ./gateway/...
```

Тесты проверяют конкурентный расчёт по категориям, отмену через контекст,
валидацию и ответ `504 Gateway Timeout`.
