package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Glide28/go_hw_09/ledger/internal/domain"
)

type budgetRepository struct {
	budget    *domain.Budget
	listCalls int
	revisions *expenseRepository
}

func (r *budgetRepository) Upsert(_ context.Context, budget domain.Budget) (domain.Budget, error) {
	r.budget = &budget
	if r.revisions != nil {
		r.revisions.revision++
	}
	return budget, nil
}
func (r *budgetRepository) GetByCategory(_ context.Context, category string) (domain.Budget, bool, error) {
	if r.budget == nil || r.budget.Category != category {
		return domain.Budget{}, false, nil
	}
	return *r.budget, true, nil
}
func (r *budgetRepository) List(context.Context) ([]domain.Budget, error) {
	r.listCalls++
	if r.budget == nil {
		return nil, nil
	}
	return []domain.Budget{*r.budget}, nil
}

type memoryCache struct {
	values map[string][]byte
	ttl    time.Duration
	err    error
}

func (c *memoryCache) Get(_ context.Context, key string) ([]byte, error) {
	if c.err != nil {
		return nil, c.err
	}
	value, ok := c.values[key]
	if !ok {
		return nil, domain.ErrCacheMiss
	}
	return value, nil
}

func (c *memoryCache) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	if c.err != nil {
		return c.err
	}
	if c.values == nil {
		c.values = make(map[string][]byte)
	}
	c.values[key] = value
	c.ttl = ttl
	return nil
}

type expenseRepository struct {
	spent          float64
	items          []domain.Transaction
	categoryTotals map[string]float64
	delay          time.Duration
	revision       int64
	reportCalls    int
}

func (r *expenseRepository) Revision(context.Context) (int64, error) { return r.revision, nil }

func (r *expenseRepository) Add(_ context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	transaction.ID = len(r.items) + 1
	r.items = append(r.items, transaction)
	r.spent += transaction.Amount
	r.revision++
	return transaction, nil
}
func (r *expenseRepository) List(context.Context) ([]domain.Transaction, error) { return r.items, nil }
func (r *expenseRepository) SumByCategory(context.Context, string) (float64, error) {
	return r.spent, nil
}
func (r *expenseRepository) Categories(context.Context, time.Time, time.Time) ([]string, error) {
	r.reportCalls++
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

func TestListBudgetsUsesRedisCache(t *testing.T) {
	repository := &budgetRepository{budget: &domain.Budget{Category: "еда", Limit: 5000}}
	cache := &memoryCache{values: make(map[string][]byte)}
	application := New(repository, &expenseRepository{}, cache)

	ctx := domain.WithOwner(context.Background(), "alice")
	first, err := application.ListBudgets(ctx)
	if err != nil || len(first) != 1 {
		t.Fatalf("first ListBudgets() = %+v, %v", first, err)
	}
	if repository.listCalls != 1 {
		t.Fatalf("repository calls after cache miss = %d, want 1", repository.listCalls)
	}

	repository.budget = &domain.Budget{Category: "транспорт", Limit: 7000}
	second, err := application.ListBudgets(ctx)
	if err != nil || len(second) != 1 || second[0].Category != "еда" {
		t.Fatalf("cached ListBudgets() = %+v, %v", second, err)
	}
	if repository.listCalls != 1 {
		t.Fatalf("repository calls after cache hit = %d, want 1", repository.listCalls)
	}
	if cache.ttl != 20*time.Second {
		t.Fatalf("cached budget TTL = %s", cache.ttl)
	}
	other, err := application.ListBudgets(domain.WithOwner(context.Background(), "bob"))
	if err != nil || len(other) != 1 || other[0].Category != "транспорт" || repository.listCalls != 2 {
		t.Fatalf("cache leaked across users: %+v, %v", other, err)
	}
}

func TestSetBudgetInvalidatesCachedList(t *testing.T) {
	expenses := &expenseRepository{}
	budgets := &budgetRepository{budget: &domain.Budget{Category: "еда", Limit: 5000}, revisions: expenses}
	application := New(budgets, expenses, &memoryCache{})
	ctx := domain.WithOwner(context.Background(), "alice")
	if _, err := application.ListBudgets(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := application.SetBudget(ctx, domain.Budget{Category: "еда", Limit: 6000})
	if err != nil {
		t.Fatal(err)
	}
	items, err := application.ListBudgets(ctx)
	if err != nil || len(items) != 1 || items[0].Limit != 6000 || budgets.listCalls != 2 {
		t.Fatalf("budget list after update = %+v, %v", items, err)
	}
}

func TestReportCacheRefreshesAfterWriteEvenWhenRedisIsUnavailable(t *testing.T) {
	cache := &memoryCache{}
	expenses := &expenseRepository{spent: 130}
	application := New(&budgetRepository{}, expenses, cache)
	ctx := domain.WithOwner(context.Background(), "alice")
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 29)
	read := func(want float64, calls int) {
		t.Helper()
		items, err := application.GetReportSummary(ctx, from, to)
		if err != nil || len(items) != 1 || items[0].Total != want || expenses.reportCalls != calls {
			t.Fatalf("summary = %+v, %v; repository calls = %d; want total=%v calls=%d",
				items, err, expenses.reportCalls, want, calls)
		}
	}
	read(130, 1)
	read(130, 1)
	if cache.ttl != 30*time.Second {
		t.Fatalf("report TTL: %s", cache.ttl)
	}
	cache.err = errors.New("Redis unavailable")
	tx := domain.Transaction{Category: "еда", Amount: 20, Date: from}
	if _, err := application.AddTransaction(ctx, tx); err != nil {
		t.Fatal(err)
	}
	read(150, 2)
	cache.err = nil
	read(150, 3)
	read(150, 3)
	for key := range cache.values {
		cache.values[key] = []byte("broken JSON")
	}
	read(150, 4)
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
