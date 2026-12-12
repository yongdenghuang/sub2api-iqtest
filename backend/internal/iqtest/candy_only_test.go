package iqtest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCandyOnlyNormalizesLegacyPlans(t *testing.T) {
	candy := CheckConfig{Kind: TestCandy, Model: "custom", Prompt: "puzzle", CandyMode: CandyModeFinal, TimeoutSeconds: 42}
	p := validPlan()
	p.Checks = []CheckConfig{{Kind: TestPelicanSVG, Prompt: "draw"}, candy}
	require.NoError(t, p.Normalize())
	require.Equal(t, []CheckConfig{candy}, p.Checks)
	p.Checks = []CheckConfig{{Kind: TestPelicanSVG}}
	require.ErrorIs(t, p.Normalize(), errCandyRequired)
}

func TestCandyOnlyAPIRejectsNewSVGRequests(t *testing.T) {
	router := gin.New()
	(&Service{}).RegisterRoutes(router.Group(""))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/admin/iqtest/defaults", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"check_kinds":["candy"]`)
	require.NotContains(t, w.Body.String(), "pelican")
	for _, path := range []string{"/admin/iqtest/plans", "/admin/iqtest/runs/adhoc"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(
			`{"name":"legacy","account_ids":[1],"checks":[{"kind":"pelican_svg"}]}`)))
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), errCandyRequired.Error())
	}
}

// Enter the engine directly to simulate old plans that bypass API validation.
func TestCandyOnlyEngineIgnoresRetiredChecks(t *testing.T) {
	for _, trigger := range []string{"schedule", "manual", "adhoc", "quota_recovery"} {
		t.Run(trigger, func(t *testing.T) {
			ctx := context.Background()
			repo := newMemRepo()
			var mu sync.Mutex
			var calls []int64
			tester := reply("21", &calls, &mu)
			e := newTestEngine(repo, []*service.Account{acct(1), acct(2)}, tester)
			p := newPlan()
			p.ScopeType, p.AccountIDs = ScopeAccounts, []int64{1}
			p.Checks = []CheckConfig{{Kind: TestPelicanSVG, Prompt: "draw"}}
			_, err := e.Prepare(ctx, p, trigger)
			require.ErrorIs(t, err, errCandyRequired)
			require.Zero(t, repo.runs)
			p.Checks = append(p.Checks, CheckConfig{Kind: TestCandy, Prompt: "my candy prompt"})
			pr, err := e.Prepare(ctx, p, trigger)
			require.NoError(t, err)
			require.Equal(t, "my candy prompt", pr.check.Prompt)
			if trigger == "quota_recovery" {
				pr.RecoveryChecks = map[int64]map[TestKind]bool{1: {TestCandy: true, TestPelicanSVG: true}}
				for _, kind := range []TestKind{TestCandy, TestPelicanSVG} {
					repo.states[skey(1, kind)] = &StateRow{AccountState: AccountState{LastOutcome: OutcomeInfraError, LastReason: ReasonQuotaExhausted}}
				}
			}
			stats := e.Execute(ctx, pr)
			require.Equal(t, RunStats{Accounts: 1, Requests: 1, Pass: 1}, stats)
			require.Equal(t, []int64{1}, calls)
			require.Len(t, repo.results, 1)
			require.Equal(t, TestCandy, repo.results[0].Kind)
		})
	}
}

func TestCandyOnlyRecoveryIgnoresPendingSVG(t *testing.T) {
	// No DB lookup or run is needed for either ad-hoc or scheduled SVG retries.
	s := NewScheduler(nil, nil, nil, nil)
	s.launchQuotaRecovery(context.Background(), []quotaBlockedCheck{
		{PlanID: 0, AccountID: 1, Kind: TestPelicanSVG},
		{PlanID: 42, AccountID: 1, Kind: TestPelicanSVG},
	})
}
