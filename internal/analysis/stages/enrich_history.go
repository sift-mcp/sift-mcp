package stages

import (
	"context"
	"time"

	"sift/internal/core"
)

type EnrichHistoryStage struct {
	repo core.ReportRepository
}

func NewEnrichHistoryStage(repo core.ReportRepository) *EnrichHistoryStage {
	return &EnrichHistoryStage{repo: repo}
}

func (s *EnrichHistoryStage) Name() string {
	return "enrich_history"
}

type enrichWindow struct {
	reportID     string
	oneDayAgo    time.Time
	sevenDaysAgo time.Time
	totalReports int64
}

func (s *EnrichHistoryStage) Process(ctx context.Context, report *core.TestReport, result *core.AnalysisResult) {
	if s.repo == nil {
		return
	}

	window := enrichWindow{
		reportID:     report.ID,
		oneDayAgo:    report.Timestamp.Add(-24 * time.Hour),
		sevenDaysAgo: report.Timestamp.Add(-7 * 24 * time.Hour),
	}
	if total, err := s.repo.Count(ctx); err == nil {
		window.totalReports = total
	}

	for i := range result.FailedTests {
		failedTest := &result.FailedTests[i]
		if failedTest.HistoricalContext == nil {
			failedTest.HistoricalContext = &core.HistoricalContext{}
		}
		s.enrichCounts(ctx, failedTest, window)
		s.enrichSeen(ctx, failedTest)
		s.enrichFlakiness(ctx, failedTest, window.totalReports)
	}
}

func (s *EnrichHistoryStage) enrichCounts(ctx context.Context, failedTest *core.FailedTestInfo, window enrichWindow) {
	hc := failedTest.HistoricalContext
	if count, err := s.repo.GetTestFailureCounts(ctx, failedTest.Name, window.oneDayAgo, window.reportID); err == nil {
		hc.FailureCount24h = count
	}
	if count, err := s.repo.GetTestFailureCounts(ctx, failedTest.Name, window.sevenDaysAgo, window.reportID); err == nil {
		hc.FailureCount7d = count
	}
}

func (s *EnrichHistoryStage) enrichSeen(ctx context.Context, failedTest *core.FailedTestInfo) {
	hc := failedTest.HistoricalContext
	if lastSuccess, err := s.repo.GetTestLastSuccess(ctx, failedTest.Name); err == nil && !lastSuccess.IsZero() {
		hc.LastSeen = lastSuccess
	}
	if hc.ErrorFingerprint == "" {
		return
	}
	occurrences, firstSeen, lastSeen, err := s.repo.GetErrorFingerprint(ctx, hc.ErrorFingerprint)
	if err == nil && occurrences > 0 {
		hc.FirstSeen = firstSeen
		hc.LastSeen = lastSeen
	}
}

func (s *EnrichHistoryStage) enrichFlakiness(ctx context.Context, failedTest *core.FailedTestInfo, totalReports int64) {
	if totalReports <= 0 {
		return
	}
	failureReports, err := s.repo.GetFailureHistory(ctx, failedTest.Name, int(totalReports))
	if err != nil {
		return
	}
	passCount := int(totalReports) - len(failureReports)
	failedTest.HistoricalContext.IsFlaky = len(failureReports) > 0 && passCount > 0
}
