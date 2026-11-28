# Ledger

**Группа:** BHEMBD-25  
**Студент:** Арсений Паниклов

Ledger хранит бюджеты и транзакции раздельно по аккаунтам в PostgreSQL.
Кэш Redis хранит отчёты 30 секунд и бюджеты 20 секунд. Версия ключей
меняется в той же операции PostgreSQL, что и запись данных.

```powershell
psql $env:DATABASE_URL -v ON_ERROR_STOP=1 -f ./ledger/migrations/00001_create_ledger_tables.up.sql
psql $env:DATABASE_URL -v ON_ERROR_STOP=1 -f ./ledger/migrations/00002_partition_accounts.up.sql
```

Переменные окружения: `DATABASE_URL`, `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD`,
`LEDGER_SHARED_SECRET` для запуска отдельного gRPC-сервера. Инструкции по
обновлению существующей базы находятся в корневом README.
