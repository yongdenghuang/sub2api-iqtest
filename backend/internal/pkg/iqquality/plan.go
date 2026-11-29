package iqquality

import (
	"context"
	"fmt"
	"strings"
)

// Plan filter for the admin account list: lets the iqtest fork hide ChatGPT
// Plus accounts (credentials.plan_type) without touching upstream signatures.
type planKey struct{}

const (
	PlanFilterNoPlus = "no_plus"
	PlanFilterPlus   = "plus"
	PlanFilterPro    = "pro"
)

func WithPlanFilter(ctx context.Context, value string) (context.Context, error) {
	value = strings.TrimSpace(value)
	switch value {
	case "", PlanFilterNoPlus, PlanFilterPlus, PlanFilterPro:
		return context.WithValue(ctx, planKey{}, value), nil
	default:
		return nil, fmt.Errorf("invalid plan filter")
	}
}

func PlanFromContext(ctx context.Context) string {
	value, _ := ctx.Value(planKey{}).(string)
	return value
}

// PlanSQL returns a boolean SQL condition for the plan filter, or "" for no
// filter. credentials must be a trusted SQL column expression, never request
// input. Accounts without a plan_type (API keys, other platforms) only match
// no_plus.
func PlanSQL(filter, credentials string) string {
	plan := "COALESCE(LOWER(" + credentials + " ->> 'plan_type'), '')"
	switch filter {
	case PlanFilterNoPlus:
		return plan + " <> 'plus'"
	case PlanFilterPlus:
		return plan + " = 'plus'"
	case PlanFilterPro:
		return plan + " LIKE 'pro%'"
	}
	return ""
}
