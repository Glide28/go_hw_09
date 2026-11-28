package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Glide28/go_hw_09/ledger/internal/domain"
)

type BudgetRepository struct{ db *sql.DB }
type ExpenseRepository struct{ db *sql.DB }

func NewBudgetRepository(db *sql.DB) *BudgetRepository   { return &BudgetRepository{db: db} }
func NewExpenseRepository(db *sql.DB) *ExpenseRepository { return &ExpenseRepository{db: db} }

func ownerID(ctx context.Context) (string, error) {
	owner := domain.Owner(ctx)
	if owner == "" {
		return "", domain.ErrMissingOwner
	}
	return owner, nil
}

func (r *ExpenseRepository) Revision(ctx context.Context) (int64, error) {
	owner, err := ownerID(ctx)
	if err != nil {
		return 0, err
	}
	var revision int64
	err = r.db.QueryRowContext(ctx,
		`SELECT COALESCE((SELECT revision FROM cache_revisions WHERE owner_id = $1), 0)`,
		owner,
	).Scan(&revision)
	return revision, err
}

func (r *BudgetRepository) Upsert(ctx context.Context, budget domain.Budget) (domain.Budget, error) {
	owner, err := ownerID(ctx)
	if err != nil {
		return domain.Budget{}, err
	}
	_, err = r.db.ExecContext(ctx, `
		WITH saved AS (
			INSERT INTO budgets(owner_id, category, limit_amount)
			VALUES ($1, $2, $3)
			ON CONFLICT(owner_id, category) DO UPDATE SET limit_amount = EXCLUDED.limit_amount
			RETURNING owner_id
		)
		INSERT INTO cache_revisions(owner_id, revision)
		SELECT owner_id, 1 FROM saved
		ON CONFLICT(owner_id) DO UPDATE SET revision = cache_revisions.revision + 1`,
		owner, budget.Category, budget.Limit)
	if err != nil {
		return domain.Budget{}, fmt.Errorf("upsert budget: %w", err)
	}
	return budget, nil
}

func (r *BudgetRepository) GetByCategory(ctx context.Context, category string) (domain.Budget, bool, error) {
	var budget domain.Budget
	owner, err := ownerID(ctx)
	if err != nil {
		return budget, false, err
	}
	err = r.db.QueryRowContext(ctx,
		`SELECT category, limit_amount FROM budgets WHERE owner_id = $1 AND category = $2`, owner, category,
	).Scan(&budget.Category, &budget.Limit)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Budget{}, false, nil
	}
	if err != nil {
		return domain.Budget{}, false, fmt.Errorf("get budget: %w", err)
	}
	return budget, true, nil
}

func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	owner, err := ownerID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT category, limit_amount FROM budgets WHERE owner_id = $1 ORDER BY category`, owner)
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	defer rows.Close()
	result := make([]domain.Budget, 0)
	for rows.Next() {
		var budget domain.Budget
		if err := rows.Scan(&budget.Category, &budget.Limit); err != nil {
			return nil, fmt.Errorf("scan budget: %w", err)
		}
		result = append(result, budget)
	}
	return result, rows.Err()
}

func (r *ExpenseRepository) Add(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	owner, err := ownerID(ctx)
	if err != nil {
		return domain.Transaction{}, err
	}
	err = r.db.QueryRowContext(ctx, `
		WITH saved AS (
			INSERT INTO expenses(owner_id, amount, category, description, date)
			VALUES ($1, $2, $3, $4, $5) RETURNING id, owner_id
		), revised AS (
			INSERT INTO cache_revisions(owner_id, revision)
			SELECT owner_id, 1 FROM saved
			ON CONFLICT(owner_id) DO UPDATE SET revision = cache_revisions.revision + 1
		)
		SELECT id FROM saved`, owner, transaction.Amount, transaction.Category, transaction.Description, transaction.Date,
	).Scan(&transaction.ID)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("add transaction: %w", err)
	}
	return transaction, nil
}

func (r *ExpenseRepository) List(ctx context.Context) ([]domain.Transaction, error) {
	owner, err := ownerID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, amount, category, description, date
		FROM expenses
		WHERE owner_id = $1
		ORDER BY date DESC, id DESC`, owner)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()
	result := make([]domain.Transaction, 0)
	for rows.Next() {
		var transaction domain.Transaction
		if err := rows.Scan(&transaction.ID, &transaction.Amount, &transaction.Category, &transaction.Description, &transaction.Date); err != nil {
			return nil, fmt.Errorf("scan transaction: %w", err)
		}
		result = append(result, transaction)
	}
	return result, rows.Err()
}

func (r *ExpenseRepository) SumByCategory(ctx context.Context, category string) (float64, error) {
	var total float64
	owner, err := ownerID(ctx)
	if err != nil {
		return 0, err
	}
	if err := r.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(amount), 0) FROM expenses WHERE owner_id = $1 AND category = $2`, owner, category,
	).Scan(&total); err != nil {
		return 0, fmt.Errorf("sum expenses: %w", err)
	}
	return total, nil
}

func (r *ExpenseRepository) Categories(ctx context.Context, from, to time.Time) ([]string, error) {
	owner, err := ownerID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT category
		FROM expenses
		WHERE owner_id = $1 AND date BETWEEN $2 AND $3
		ORDER BY category`, owner, from, to)
	if err != nil {
		return nil, fmt.Errorf("list report categories: %w", err)
	}
	defer rows.Close()
	result := make([]string, 0)
	for rows.Next() {
		var category string
		if err := rows.Scan(&category); err != nil {
			return nil, fmt.Errorf("scan report category: %w", err)
		}
		result = append(result, category)
	}
	return result, rows.Err()
}

func (r *ExpenseRepository) SumByCategoryPeriod(
	ctx context.Context,
	category string,
	from, to time.Time,
) (float64, error) {
	var total float64
	owner, err := ownerID(ctx)
	if err != nil {
		return 0, err
	}
	err = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0)
		FROM expenses
		WHERE owner_id = $1 AND category = $2 AND date BETWEEN $3 AND $4`, owner, category, from, to,
	).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("sum report category %q: %w", category, err)
	}
	return total, nil
}
