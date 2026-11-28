# CashCraft — система аналитики личных трат

**Группа:** BHEMBD-25  
**Студент:** Арсений Паниклов

Итоговый проект по Go и часть итогового задания по нереляционным базам данных.
Сервис позволяет вести расходы и бюджеты, строить отчёты, импортировать и
экспортировать CSV и работать с API из Google Таблиц.

## Возможности

- регистрация и вход с выдачей JWT;
- защищённый HTTP API для транзакций, бюджетов и отчётов;
- PostgreSQL и миграции схемы;
- контроль превышения бюджета;
- Redis-кэш отчётов (TTL 30 секунд) и списка бюджетов (TTL 20 секунд);
- отдельный процесс Ledger с gRPC API и Gateway-клиентом;
- импорт и экспорт транзакций в CSV;
- конкурентный расчёт отчёта по категориям;
- единые JSON-ошибки и таймауты запросов;
- Docker Compose для PostgreSQL, Redis и Gateway;
- OpenAPI-описание и пример Google Apps Script.

## Структура

```text
gateway/                    HTTP API, JWT middleware и gRPC-клиент
ledger/                     gRPC-сервер, бизнес-логика и доступ к данным
  internal/domain/          сущности и контракты
  internal/service/         бюджеты, транзакции, отчёты и кэш
  internal/repository/      PostgreSQL и Redis
  migrations/               схема БД
openapi.yaml                спецификация API
google-apps-script.js       интеграция с Google Таблицами
docker-compose.yml          локальное окружение
```

Направление зависимостей: `HTTP Gateway → gRPC Ledger → Service → Domain`. PostgreSQL и Redis
подключаются в слое приложения, поэтому бизнес-логика не зависит от деталей
хранения.

## Быстрый запуск

1. Создайте локальный файл окружения:

```powershell
Copy-Item .env.example .env
```

2. Задайте разные случайные значения длиной не меньше 24 символов для
   `JWT_SECRET` и `LEDGER_SHARED_SECRET`. Значения Compose по умолчанию
   предназначены для локальной разработки. gRPC Ledger доступен только в
   сети Compose. Для развёртывания между хостами используйте TLS.

3. Запустите проект:

```powershell
docker compose up --build -d
docker compose logs -f gateway
```

4. Проверьте доступность:

```powershell
curl.exe http://localhost:8080/ping
```

При первом запуске PostgreSQL применяет обе миграции из `ledger/migrations`.
Если том c предыдущей версией уже существует, примените обновление один раз
перед запуском новых Gateway и Ledger:

```powershell
docker compose up -d --wait postgres
Get-Content -Raw ledger/migrations/00002_partition_accounts.up.sql |
  docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U postgres -d cashapp
docker compose up --build -d
```

Старые строки сохраняются без владельца и остаются скрытыми от новых
аккаунтов. Перед переносом старых строк оператору нужно установить их
владельца. Учётные записи из предыдущего Gateway хранились в памяти.
Для новой схемы зарегистрируйтесь и войдите повторно, чтобы получить JWT
с новым идентификатором аккаунта.

## Регистрация и авторизация

```powershell
curl.exe -X POST http://localhost:8080/api/auth/register `
  -H "Content-Type: application/json" `
  -d '{"email":"student@example.com","password":"strong-password"}'

curl.exe -X POST http://localhost:8080/api/auth/login `
  -H "Content-Type: application/json" `
  -d '{"email":"student@example.com","password":"strong-password"}'
```

Скопируйте поле `token` из ответа:

```powershell
$token = '<JWT_TOKEN>'
```

## Основные запросы

Создание бюджета:

```powershell
curl.exe -X POST http://localhost:8080/api/budgets `
  -H "Authorization: Bearer $token" `
  -H "Content-Type: application/json" `
  -d '{"category":"еда","limit":15000}'
```

Добавление расхода:

```powershell
curl.exe -X POST http://localhost:8080/api/transactions `
  -H "Authorization: Bearer $token" `
  -H "Content-Type: application/json" `
  -d '{"amount":1250.50,"category":"еда","description":"продукты","date":"2026-11-14"}'
```

Отчёт:

```powershell
curl.exe "http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30" `
  -H "Authorization: Bearer $token"
```

### Что исправлено после проверки по НБД

- **Актуальность отчётов.** Запись транзакции или бюджета и увеличение
  версии аккаунта происходят атомарно в PostgreSQL. Следующее чтение
  строит ключ с новой версией, поэтому старое значение не используется,
  даже если Redis был недоступен во время записи. Старые записи удаляются
  по TTL.
- **Разделение аккаунтов.** Gateway хранит bcrypt-хэши паролей в PostgreSQL,
  проверяет JWT и передаёт ID аккаунта Ledger по защищённому общим секретом
  внутреннему gRPC-каналу. Ledger фильтрует SQL по владельцу, включая
  лимиты бюджета, CSV и агрегации. ID аккаунта входит в ключ Redis.
- **Поведение при сбое Redis.** Промах кэша — штатный. Сбои чтения, записи и
  декодирования логируются в Ledger, приложение читает PostgreSQL.
- **TTL.** Ключи имеют формат `cashcraft:v2:<owner>:<revision>:report:summary:<from>:<to>`
  (30 секунд) и `cashcraft:v2:<owner>:<revision>:budgets:all` (20 секунд).

## CSV

Экспорт:

```powershell
curl.exe http://localhost:8080/api/transactions/export.csv `
  -H "Authorization: Bearer $token" -o transactions.csv
```

Импорт принимает `text/csv` со столбцами `amount,category,description,date`:

```powershell
curl.exe -X POST http://localhost:8080/api/transactions/import.csv `
  -H "Authorization: Bearer $token" `
  -H "Content-Type: text/csv" `
  --data-binary '@transactions.csv'
```

## Проверка

```powershell
go test ./gateway/... ./ledger/...
docker compose config --quiet
.\scripts\test-cache.ps1
```

Тесты Ledger проверяют попадание в кэш, TTL, разделение ключей, обновление
отчёта и бюджета, возврат к PostgreSQL после сбоя Redis и повреждённого JSON.

## Google Таблицы

1. Создайте листы `Transactions` и `Report`.
2. В `Transactions` используйте столбцы: сумма, категория, описание, дата.
3. В `Report!B1` и `Report!B2` укажите начало и конец периода.
4. Откройте **Расширения → Apps Script** и вставьте содержимое
   `google-apps-script.js`.
5. Укажите публичный адрес Gateway в `API_BASE`.
6. Один раз выполните `login(email, password)`, затем используйте
   `addTransactionFromActiveRow()` и `loadMonthlyReport()`.

## Документация и проверка

OpenAPI: [openapi.yaml](openapi.yaml).

```powershell
go test ./ledger/... ./gateway/...
go test -race ./ledger/... ./gateway/...
go vet ./ledger/... ./gateway/...
go test -coverprofile=cover.out ./ledger/... ./gateway/...
```

Остановка:

```powershell
docker compose down
```
