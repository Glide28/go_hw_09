package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Glide28/go_hw_09/ledger/internal/domain"
)

type budgetRepository struct{ budget *domain.Budget }

func (r *budgetRepository) Upsert(_ context.Context, budget domain.Budget) (domain.Budget, error) {
	r.budget = &budget
	return budget, nil
}
func (r *budgetRepository) GetByCategory(_ context.Context, category string) (domain.Budget, bool, error) {
	if r.budget == nil || r.budget.Category != category {
		return domain.Budget{}, false, nil
	}
	return *r.budget, true, nil
}
func (r *budgetRepository) List(context.Context) ([]domain.Budget, error) {
	if r.budget == nil {
		return nil, nil
	}
	return []domain.Budget{*r.budget}, nil
}

type expenseRepository struct {
	spent          float64
	items          []domain.Transaction
	categoryTotals map[string]float64
	delay          time.Duration
}

func (r *expenseRepository) Add(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	transaction.ID = len(r.items) + 1
	r.items = append(r.items, transaction)
	return transaction, nil
}
func (r *expenseRepository) List(context.Context) ([]domain.Transaction, error) { return r.items, nil }
func (r *expenseRepository) SumByCategory(context.Context, string) (float64, error) {
	return r.spent, nil
}
func (r *expenseRepository) Categories(context.Context, time.Time, time.Time) ([]string, error) {
	if len(r.categoryTotals) == 0 {
		return []string{"еда"}, nil
	}
	result := make([]string, 0, len(r.categoryTotals))
	for category := range r.categoryTotals {
		result = append(result, category)
	}
	return result, nil
}
func (r *expenseRepository) SumByCategoryPeriod(
	ctx context.Context,
	category string,
	_, _ time.Time,
) (float64, error) {
	if r.delay > 0 {
		select {
		case <-time.After(r.delay):
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	if r.categoryTotals != nil {
		return r.categoryTotals[category], nil
	}
	return r.spent, nil
}

func TestAddTransactionChecksBudget(t *testing.T) {
	budgets := &budgetRepository{budget: &domain.Budget{Category: "еда", Limit: 5000}}
	expenses := &expenseRepository{spent: 3000}
	application := New(budgets, expenses, nil)

	_, err := application.AddTransaction(context.Background(), domain.Transaction{
		Amount: 2500, Category: "еда", Date: time.Now(),
	})
	if !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded, got %v", err)
	}
}

func TestSetBudgetTrimsCategory(t *testing.T) {
	budgets := &budgetRepository{}
	application := New(budgets, &expenseRepository{}, nil)
	created, err := application.SetBudget(context.Background(), domain.Budget{Category: "  еда ", Limit: 5000})
	if err != nil || created.Category != "еда" {
		t.Fatalf("SetBudget() = %+v, %v", created, err)
	}
}

func TestValidation(t *testing.T) {
	application := New(&budgetRepository{}, &expenseRepository{}, nil)
	_, err := application.AddTransaction(context.Background(), domain.Transaction{Amount: 0, Category: "еда", Date: time.Now()})
	if err == nil {
		t.Fatal("zero amount must fail")
	}
}

func TestReportSummaryCalculatesCategories(t *testing.T) {
	expenses := &expenseRepository{categoryTotals: map[string]float64{
		"еда": 1250, "транспорт": 780,
	}}
	application := New(&budgetRepository{}, expenses, nil)

	items, err := application.GetReportSummary(
		context.Background(),
		time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Category != "еда" || items[1].Category != "транспорт" {
		t.Fatalf("unexpected report: %+v", items)
	}
}

func TestReportSummaryStopsOnContextCancellation(t *testing.T) {
	expenses := &expenseRepository{categoryTotals: map[string]float64{"еда": 1250}, delay: time.Second}
	application := New(&budgetRepository{}, expenses, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	_, err := application.GetReportSummary(ctx, time.Now().AddDate(0, -1, 0), time.Now())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}
