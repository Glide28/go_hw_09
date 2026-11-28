BEGIN;

-- Abort rather than merge data from different accounts or drop credentials.
DO $$
BEGIN
    IF EXISTS (SELECT FROM accounts) THEN
        RAISE EXCEPTION 'Account migration cannot be reversed with registered users';
    END IF;
END $$;
DROP INDEX IF EXISTS idx_expenses_owner_category_date;
DROP INDEX IF EXISTS idx_expenses_owner_date;
DROP INDEX IF EXISTS idx_budgets_owner_category;
ALTER TABLE expenses DROP COLUMN IF EXISTS owner_id;
ALTER TABLE budgets DROP COLUMN IF EXISTS owner_id;
ALTER TABLE budgets ADD CONSTRAINT budgets_category_key UNIQUE (category);
DROP TABLE IF EXISTS cache_revisions;
DROP TABLE IF EXISTS accounts;
COMMIT;
