package repository

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceRepositoryListAddsOneBatchOnlyForEnabledFingerprintPlans(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			repo := &intelligenceMonitorRepository{db: db}
			mock.ExpectQuery(regexp.QuoteMeta(intelligencePlanSourceNamesSQL)).WithArgs(pq.Array([]int64{3, 4})).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "pelican_enabled", "fingerprint_enabled"}).AddRow(3, "Current source", !enabled, enabled).AddRow(4, nil, true, false))
			pelicanIDs := []int64{3, 4}
			if enabled {
				pelicanIDs = []int64{4}
			}
			mock.ExpectQuery(regexp.QuoteMeta(intelligencePlanRecentRunsSQL)).WithArgs(pq.Array(pelicanIDs), service.IntelligenceMonitorRetainedRuns, service.IntelligenceMonitorTestPelican).WillReturnRows(sqlmock.NewRows(strings.Split(intelligenceRunColumns, ",")))
			if enabled {
				require.NotContains(t, intelligencePlanRecentRunsSQL, "fingerprint_detail")
				summaries := sqlmock.NewRows(strings.Split(intelligenceRunColumns, ","))
				for i, payload := range []string{`{}`, `{"verdict":"match","matched_model":"gpt-6.2-sol"}`} {
					summaries.AddRow(i+1, 3, "Plan", []string{"running", "succeeded"}[i], "manual", "gpt-6.2-sol", "high", "",
						"external", "Example", "", "{}", nil, "{}", "responses", 600, "", "", nil, nil, nil, nil, "", time.Now(), "fingerprint", payload)
				}
				mock.ExpectQuery(regexp.QuoteMeta(intelligencePlanRecentRunsSQL)).WithArgs(pq.Array([]int64{3}), service.IntelligenceMonitorFingerprintRetainedRuns, service.IntelligenceMonitorTestFingerprint).WillReturnRows(summaries)
			}
			data, err := repo.LoadPlanListData(context.Background(), []int64{3, 4, 3, 0, -1})
			require.NoError(t, err)
			require.Equal(t, "Current source", data.SourceNames[3])
			require.NotNil(t, data.FingerprintRuns)
			if enabled {
				history := data.FingerprintRuns[3]
				require.Len(t, history, 2)
				require.Nil(t, history[0].Fingerprint)
				require.Equal(t, &service.IntelligenceFingerprint{Verdict: "match", MatchedModel: "gpt-6.2-sol"}, history[1].Fingerprint)
				require.Nil(t, history[1].FingerprintDetail)
			} else {
				require.Empty(t, data.FingerprintRuns)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
