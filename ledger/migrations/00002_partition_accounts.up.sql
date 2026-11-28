BEGIN;

CREATE TABLE IF NOT EXISTS accounts (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    password_hash BYTEA NOT NULL
);

CREATE TABLE IF NOT EXISTS cache_revisions (
    owner_id TEXT PRIMARY KEY REFERENCES accounts(id),
    revision BIGINT NOT NULL
);

-- Old rows have no verified owner. Keep them intact and outside all accounts.
ALTER TABLE budgets ADD COLUMN IF NOT EXISTS owner_id TEXT REFERENCES accounts(id);
ALTER TABLE expenses ADD COLUMN IF NOT EXISTS owner_id TEXT REFERENCES accounts(id);
ALTER TABLE budgets DROP CONSTRAINT IF EXISTS budgets_category_key;
CREATE UNIQUE INDEX IF NOT EXISTS idx_budgets_owner_category ON budgets(owner_id, category);
CREATE INDEX IF NOT EXISTS idx_expenses_owner_date ON expenses(owner_id, date);
CREATE INDEX IF NOT EXISTS idx_expenses_owner_category_date ON expenses(owner_id, category, date);

COMMIT;
