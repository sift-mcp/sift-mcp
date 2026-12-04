package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"sift/internal/core"
)

type Tools struct {
	parser  core.ReportParser
	service core.AnalysisService
	repo    core.ReportRepository
}

func NewTools(parser core.ReportParser, service core.AnalysisService, repo core.ReportRepository) *Tools {
	return &Tools{
		parser:  parser,
		service: service,
		repo:    repo,
	}
}

func (t *Tools) RegisterAll(handler *Handler) {
	handler.RegisterTool(t.ingestReportTool(), t.ingestReport)
	handler.RegisterTool(t.analyzeResultsTool(), t.analyzeResults)
	handler.RegisterTool(t.getFailureHistoryTool(), t.getFailureHistory)
	handler.RegisterTool(t.getFlakyTestsTool(), t.getFlakyTests)
	handler.RegisterTool(t.getReportStatsTool(), t.getReportStats)
	handler.RegisterTool(t.getSeverityTrendTool(), t.getSeverityTrend)
}

func (t *Tools) ingestReportTool() Tool {
	return Tool{
		Name:        "ingest_report",
		Description: "Ingest a base64-encoded JUnit XML report. Parses the XML, runs the analysis pipeline, stores in database, and returns the analysis summary. Never returns raw XML.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"report_xml_base64": {
					Type:        "string",
					Description: "Base64-encoded JUnit XML report content",
				},
				"source": {
					Type:        "string",
					Description: "Label for the report source (e.g., 'ci-pipeline', 'local-tests')",
					Default:     "mcp-upload",
				},
			},
			Required: []string{"report_xml_base64"},
		},
	}
}

func (t *Tools) ingestReport(ctx context.Context, args map[string]interface{}) ToolsCallResult {
	b64, ok := args["report_xml_base64"].(string)
	if !ok || b64 == "" {
		return ErrorResult("report_xml_base64 parameter is required")
	}

	xmlData, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ErrorResult(fmt.Sprintf("invalid base64 encoding: %v", err))
	}

	report, err := t.parser.Parse(xmlData)
	if err != nil {
		return ErrorResult(fmt.Sprintf("failed to parse JUnit XML: %v", err))
	}

	if source, ok := args["source"].(string); ok && source != "" {
		report.Source = source
	}

	result, err := t.service.Analyze(ctx, report)
	if err != nil {
		return ErrorResult(fmt.Sprintf("analysis failed: %v", err))
	}

	return jsonResult(result)
}

func (t *Tools) analyzeResultsTool() Tool {
	return Tool{
		Name:        "analyze_results",
		Description: "Re-analyze a previously stored test report by its ID. Runs the analysis pipeline again and returns updated results.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"report_id": {
					Type:        "string",
					Description: "UUID of the stored test report to analyze",
				},
			},
			Required: []string{"report_id"},
		},
	}
}

func (t *Tools) analyzeResults(ctx context.Context, args map[string]interface{}) ToolsCallResult {
	reportID, ok := args["report_id"].(string)
	if !ok || reportID == "" {
		return ErrorResult("report_id parameter is required")
	}

	report, err := t.repo.GetByID(ctx, reportID)
	if err != nil {
		return ErrorResult(fmt.Sprintf("report not found: %v", err))
	}

	result, err := t.service.ReAnalyze(ctx, report)
	if err != nil {
		return ErrorResult(fmt.Sprintf("analysis failed: %v", err))
	}

	return jsonResult(result)
}

func (t *Tools) getFailureHistoryTool() Tool {
	return Tool{
		Name:        "get_failure_history",
		Description: "Get failure history for a specific test name. Shows how many times it failed, when it first and last failed, and related report IDs.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"test_name": {
					Type:        "string",
					Description: "Fully qualified test name to look up",
				},
				"limit": {
					Type:        "integer",
					Description: "Maximum number of historical reports to return",
					Default:     20,
				},
			},
			Required: []string{"test_name"},
		},
	}
}

func (t *Tools) getFailureHistory(ctx context.Context, args map[string]interface{}) ToolsCallResult {
	testName, ok := args["test_name"].(string)
	if !ok || testName == "" {
		return ErrorResult("test_name parameter is required")
	}

	limit := 20
	if l, ok := args["limit"].(float64); ok {
		limit = int(l)
	}

	reports, err := t.repo.GetFailureHistory(ctx, testName, limit)
	if err != nil {
		return ErrorResult(fmt.Sprintf("failed to get failure history: %v", err))
	}

	type failureEntry struct {
		ReportID  string    `json:"report_id"`
		Timestamp time.Time `json:"timestamp"`
		Total     int       `json:"total_tests"`
		Failed    int       `json:"failed"`
		Passed    int       `json:"passed"`
	}

	entries := make([]failureEntry, 0, len(reports))
	for _, r := range reports {
		entries = append(entries, failureEntry{
			ReportID:  r.ID,
			Timestamp: r.Timestamp,
			Total:     r.TotalTests,
			Failed:    r.Failed,
			Passed:    r.Passed,
		})
	}

	result := map[string]interface{}{
		"test_name":     testName,
		"failure_count": len(entries),
		"history":       entries,
	}

	return jsonResult(result)
}

func (t *Tools) getFlakyTestsTool() Tool {
	return Tool{
		Name:        "get_flaky_tests",
		Description: "Identify flaky tests that intermittently pass and fail across stored reports. A test is flaky if it has both passes and failures in recent runs.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"time_range": {
					Type:        "string",
					Description: "Time range to analyze (e.g., 7d, 30d)",
					Default:     "7d",
				},
				"min_runs": {
					Type:        "integer",
					Description: "Minimum number of runs for a test to be considered for flakiness analysis",
					Default:     3,
				},
			},
		},
	}
}

func stringArg(args map[string]interface{}, key, fallback string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return fallback
}

func (t *Tools) reportsInRange(ctx context.Context, timeRange string) ([]*core.TestReport, error) {
	duration, err := parseTimeDuration(timeRange)
	if err != nil {
		return nil, fmt.Errorf("invalid time_range: %w", err)
	}
	end := time.Now()
	reports, err := t.repo.GetByTimeRange(ctx, end.Add(-duration), end)
	if err != nil {
		return nil, fmt.Errorf("failed to get reports: %w", err)
	}
	return reports, nil
}

func isFailure(status core.TestStatus) bool {
	return status == core.TestStatusFailed || status == core.TestStatusErrored
}

type flakyKey struct {
	Classname string
	Name      string
}

type flakyCounts struct {
	Passes   int
	Failures int
}

func countRuns(reports []*core.TestReport) map[flakyKey]*flakyCounts {
	stats := make(map[flakyKey]*flakyCounts)
	for _, report := range reports {
		for _, suite := range report.Suites {
			for _, tc := range suite.Cases {
				key := flakyKey{Classname: tc.Classname, Name: tc.Name}
				if stats[key] == nil {
					stats[key] = &flakyCounts{}
				}
				switch {
				case tc.Status == core.TestStatusPassed:
					stats[key].Passes++
				case isFailure(tc.Status):
					stats[key].Failures++
				}
			}
		}
	}
	return stats
}

func flakyFromCounts(stats map[flakyKey]*flakyCounts, minRuns int) []core.FlakyTestInfo {
	var flakyTests []core.FlakyTestInfo
	for key, s := range stats {
		totalRuns := s.Passes + s.Failures
		if totalRuns < minRuns || s.Passes == 0 || s.Failures == 0 {
			continue
		}
		flakyTests = append(flakyTests, core.FlakyTestInfo{
			Name:          key.Name,
			Classname:     key.Classname,
			FlakinessRate: float64(s.Failures) / float64(totalRuns) * 100,
			TotalRuns:     totalRuns,
			Failures:      s.Failures,
		})
	}
	sort.Slice(flakyTests, func(i, j int) bool {
		return flakyTests[i].FlakinessRate > flakyTests[j].FlakinessRate
	})
	return flakyTests
}

func (t *Tools) getFlakyTests(ctx context.Context, args map[string]interface{}) ToolsCallResult {
	timeRange := stringArg(args, "time_range", "7d")

	minRuns := 3
	if mr, ok := args["min_runs"].(float64); ok {
		minRuns = int(mr)
	}

	reports, err := t.reportsInRange(ctx, timeRange)
	if err != nil {
		return ErrorResult(err.Error())
	}

	flakyTests := flakyFromCounts(countRuns(reports), minRuns)

	return jsonResult(map[string]interface{}{
		"time_range":       timeRange,
		"reports_analyzed": len(reports),
		"flaky_tests":      flakyTests,
		"flaky_count":      len(flakyTests),
	})
}

func (t *Tools) getReportStatsTool() Tool {
	return Tool{
		Name:        "get_report_stats",
		Description: "Get overall statistics: total reports stored, aggregate pass/fail rates, and top failing tests.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"time_range": {
					Type:        "string",
					Description: "Time range to analyze (e.g., 7d, 30d, 90d)",
					Default:     "30d",
				},
			},
		},
	}
}

type topFailer struct {
	Name  string `json:"name"`
	Count int    `json:"failure_count"`
}

type reportTotals struct {
	tests, passed, failed, skipped, errored int
	failureCounts                           map[string]int
}

func sumReports(reports []*core.TestReport) reportTotals {
	totals := reportTotals{failureCounts: make(map[string]int)}
	for _, r := range reports {
		totals.tests += r.TotalTests
		totals.passed += r.Passed
		totals.failed += r.Failed
		totals.skipped += r.Skipped
		totals.errored += r.Errored
		for _, suite := range r.Suites {
			for _, tc := range suite.Cases {
				if isFailure(tc.Status) {
					totals.failureCounts[tc.Classname+"."+tc.Name]++
				}
			}
		}
	}
	return totals
}

func topFailers(failureCounts map[string]int, limit int) []topFailer {
	var top []topFailer
	for name, count := range failureCounts {
		top = append(top, topFailer{Name: name, Count: count})
	}
	sort.Slice(top, func(i, j int) bool {
		return top[i].Count > top[j].Count
	})
	if len(top) > limit {
		top = top[:limit]
	}
	return top
}

func (t *Tools) getReportStats(ctx context.Context, args map[string]interface{}) ToolsCallResult {
	timeRange := stringArg(args, "time_range", "30d")

	if _, err := parseTimeDuration(timeRange); err != nil {
		return ErrorResult(fmt.Sprintf("invalid time_range: %v", err))
	}

	totalCount, err := t.repo.Count(ctx)
	if err != nil {
		return ErrorResult(fmt.Sprintf("failed to count reports: %v", err))
	}

	reports, err := t.reportsInRange(ctx, timeRange)
	if err != nil {
		return ErrorResult(err.Error())
	}

	totals := sumReports(reports)

	passRate := float64(0)
	if totals.tests > 0 {
		passRate = float64(totals.passed) / float64(totals.tests) * 100
	}

	return jsonResult(map[string]interface{}{
		"total_reports_all_time": totalCount,
		"reports_in_range":       len(reports),
		"time_range":             timeRange,
		"total_tests":            totals.tests,
		"total_passed":           totals.passed,
		"total_failed":           totals.failed,
		"total_errored":          totals.errored,
		"total_skipped":          totals.skipped,
		"pass_rate_pct":          fmt.Sprintf("%.2f", passRate),
		"top_failing_tests":      topFailers(totals.failureCounts, 10),
	})
}

func (t *Tools) getSeverityTrendTool() Tool {
	return Tool{
		Name:        "get_severity_trend",
		Description: "Get failure severity distribution over time. Shows how critical, high, medium, and low severity failures trend across reports.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"time_range": {
					Type:        "string",
					Description: "Time range to analyze (e.g., 7d, 30d)",
					Default:     "7d",
				},
				"bucket": {
					Type:        "string",
					Description: "Time bucket size (hour, day, week)",
					Default:     "day",
					Enum:        []string{"hour", "day", "week"},
				},
			},
		},
	}
}

func severityBuckets(reports []*core.TestReport, bucket string) map[string]map[string]int {
	buckets := make(map[string]map[string]int)
	for _, report := range reports {
		bucketKey := formatBucketKey(report.Timestamp, bucket)
		for _, suite := range report.Suites {
			for _, tc := range suite.Cases {
				if !isFailure(tc.Status) {
					continue
				}
				if buckets[bucketKey] == nil {
					buckets[bucketKey] = make(map[string]int)
				}
				buckets[bucketKey][string(classifySeverityForTrend(tc))]++
			}
		}
	}
	return buckets
}

func (t *Tools) getSeverityTrend(ctx context.Context, args map[string]interface{}) ToolsCallResult {
	timeRange := stringArg(args, "time_range", "7d")
	bucket := stringArg(args, "bucket", "day")

	reports, err := t.reportsInRange(ctx, timeRange)
	if err != nil {
		return ErrorResult(err.Error())
	}

	return jsonResult(map[string]interface{}{
		"time_range": timeRange,
		"bucket":     bucket,
		"trend":      severityBuckets(reports, bucket),
	})
}

func parseCount(s, suffix string) (int, error) {
	var n int
	if _, err := fmt.Sscanf(strings.TrimSuffix(s, suffix), "%d", &n); err != nil {
		return 0, fmt.Errorf("parsing %q: %w", s, err)
	}
	return n, nil
}

func parseTimeDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 24 * time.Hour, nil
	}

	if strings.HasSuffix(s, "d") {
		days, err := parseCount(s, "d")
		return time.Duration(days) * 24 * time.Hour, err
	}

	if strings.HasSuffix(s, "w") {
		weeks, err := parseCount(s, "w")
		return time.Duration(weeks) * 7 * 24 * time.Hour, err
	}

	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("parsing %q: %w", s, err)
	}
	return d, nil
}

func formatBucketKey(t time.Time, bucket string) string {
	switch bucket {
	case "hour":
		return t.Format("2006-01-02 15:00")
	case "week":
		year, week := t.ISOWeek()
		return fmt.Sprintf("%d-W%02d", year, week)
	default:
		return t.Format("2006-01-02")
	}
}

func classifySeverityForTrend(tc core.TestCase) core.FailureSeverity {
	if tc.Status == core.TestStatusErrored {
		return core.FailureSeverityCritical
	}
	if tc.Failure == nil {
		return core.FailureSeverityMedium
	}
	return core.FailureSeverityHigh
}

func jsonResult(v interface{}) ToolsCallResult {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ErrorResult(fmt.Sprintf("failed to encode result: %v", err))
	}
	return ToolsCallResult{Content: []Content{TextContent(string(data))}}
}
