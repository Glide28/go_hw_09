package ledger

import (
	"context"

	"github.com/Glide28/go_hw_09/ledger/internal/app"
	"github.com/Glide28/go_hw_09/ledger/internal/domain"
	"github.com/Glide28/go_hw_09/ledger/internal/service"
)

type Transaction = domain.Transaction
type Budget = domain.Budget
type ReportItem = domain.ReportItem
type Service = service.Service

var ErrBudgetExceeded = domain.ErrBudgetExceeded
var ErrMissingOwner = domain.ErrMissingOwner

func WithOwner(ctx context.Context, owner string) context.Context {
	return domain.WithOwner(ctx, owner)
}

func Owner(ctx context.Context) string { return domain.Owner(ctx) }

func OpenService(ctx context.Context) (Service, func(), error) {
	return app.Open(ctx)
}
