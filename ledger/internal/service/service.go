package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Glide28/go_hw_09/ledger/internal/domain"
)

type Service interface {
	SetBudget(ctx context.Context, budget domain.Budget) (domain.Budget, error)
	ListBudgets(ctx context.Context) ([]domain.Budget, error)
	AddTransaction(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error)
	ListTransactions(ctx context.Context) ([]domain.Transaction, error)
	GetReportSummary(ctx context.Context, from, to time.Time) ([]domain.ReportItem, error)
}

type service struct {
	budgets   domain.BudgetRepository
	expenses  domain.ExpenseRepository
	cache     domain.Cache
	revisions domain.CacheRevision
}

func New(budgets domain.BudgetRepository, expenses domain.ExpenseRepository, cache domain.Cache) Service {
	revisions, _ := expenses.(domain.CacheRevision)
	return &service{budgets: budgets, expenses: expenses, cache: cache, revisions: revisions}
}

func (s *service) SetBudget(ctx context.Context, budget domain.Budget) (domain.Budget, error) {
	budget.Category = strings.TrimSpace(budget.Category)
	if err := budget.Validate(); err != nil {
		return domain.Budget{}, fmt.Errorf("invalid budget: %w", err)
	}
	return s.budgets.Upsert(ctx, budget)
}

func (s *service) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	key := s.cacheKey(ctx, "budgets:all")
	var cached []domain.Budget
	if s.readCache(ctx, key, &cached) {
		return cached, nil
	}

	budgets, err := s.budgets.List(ctx)
	if err != nil {
		return nil, err
	}
	s.writeCache(ctx, key, budgets, 20*time.Second)
	return budgets, nil
}

func (s *service) AddTransaction(ctx context.Context, transaction domain.Transaction) (domain.Transaction, error) {
	transaction.Category = strings.TrimSpace(transaction.Category)
	if err := transaction.Validate(); err != nil {
		return domain.Transaction{}, fmt.Errorf("invalid transaction: %w", err)
	}
	budget, exists, err := s.budgets.GetByCategory(ctx, transaction.Category)
	if err != nil {
		return domain.Transaction{}, err
	}
	if exists {
		spent, err := s.expenses.SumByCategory(ctx, transaction.Category)
		if err != nil {
			return domain.Transaction{}, err
		}
		if spent+transaction.Amount > budget.Limit {
			return domain.Transaction{}, domain.ErrBudgetExceeded
		}
	}
	return s.expenses.Add(ctx, transaction)
}

func (s *service) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	return s.expenses.List(ctx)
}

func (s *service) GetReportSummary(ctx context.Context, from, to time.Time) ([]domain.ReportItem, error) {
	key := s.cacheKey(ctx, fmt.Sprintf("report:summary:%s:%s", from.Format("2006-01-02"), to.Format("2006-01-02")))
	var cached []domain.ReportItem
	if s.readCache(ctx, key, &cached) {
		return cached, nil
	}
	categories, err := s.expenses.Categories(ctx, from, to)
	if err != nil {
		return nil, err
	}

	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	go reportHeartbeat(workCtx, 400*time.Millisecond)

	type categoryResult struct {
		item domain.ReportItem
		err  error
	}
	results := make(chan categoryResult, len(categories))
	var wg sync.WaitGroup
	for _, category := range categories {
		category := category
		wg.Add(1)
		go func() {
			defer wg.Done()
			total, err := s.expenses.SumByCategoryPeriod(workCtx, category, from, to)
			select {
			case results <- categoryResult{item: domain.ReportItem{Category: category, Total: total}, err: err}:
			case <-workCtx.Done():
			}
		}()
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	result := make([]domain.ReportItem, 0, len(categories))
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case entry, ok := <-results:
			if !ok {
				sort.Slice(result, func(i, j int) bool {
					return result[i].Category < result[j].Category
				})
				goto completed
			}
			if entry.err != nil {
				return nil, entry.err
			}
			result = append(result, entry.item)
		}
	}

completed:
	s.writeCache(ctx, key, result, 30*time.Second)
	return result, nil
}

func (s *service) cacheKey(ctx context.Context, resource string) string {
	owner := domain.Owner(ctx)
	if s.cache == nil || s.revisions == nil || owner == "" {
		return ""
	}
	revision, err := s.revisions.Revision(ctx)
	if err != nil {
		log.Printf("cashcraft cache: revision lookup failed: %v", err)
		return ""
	}
	return fmt.Sprintf("cashcraft:v2:%s:%d:%s", owner, revision, resource)
}

func (s *service) readCache(ctx context.Context, key string, target any) bool {
	if key == "" {
		return false
	}
	data, err := s.cache.Get(ctx, key)
	if errors.Is(err, domain.ErrCacheMiss) {
		return false
	}
	if err != nil {
		log.Printf("cashcraft cache: Redis GET failed: %v", err)
		return false
	}
	if err := json.Unmarshal(data, target); err != nil {
		log.Printf("cashcraft cache: invalid JSON: %v", err)
		return false
	}
	return true
}

func (s *service) writeCache(ctx context.Context, key string, value any, ttl time.Duration) {
	if key == "" || ctx.Err() != nil {
		return
	}
	data, err := json.Marshal(value)
	if err != nil {
		log.Printf("cashcraft cache: JSON encoding failed: %v", err)
		return
	}
	if err := s.cache.Set(ctx, key, data, ttl); err != nil {
		log.Printf("cashcraft cache: Redis SET failed: %v", err)
	}
}

func reportHeartbeat(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer func() {
		ticker.Stop()
		log.Println("report calculation stopped")
	}()
	for {
		select {
		case <-ticker.C:
			log.Println("report calculation is in progress")
		case <-ctx.Done():
			return
		}
	}
}
