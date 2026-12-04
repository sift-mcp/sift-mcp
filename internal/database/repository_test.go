package database_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"sift/internal/core"
	"sift/internal/database"
)

func openRepo(t *testing.T) *database.ReportRepository {
	t.Helper()
	provider, err := database.NewSQLiteProvider(filepath.Join(t.TempDir(), "sift.db"))
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})
	if err := database.Migrate(provider); err != nil {
		t.Fatalf("migrating: %v", err)
	}
	return database.NewReportRepository(provider.GetDB())
}

func sampleReport() *core.TestReport {
	return &core.TestReport{
		ID:         "report-1",
		Timestamp:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Source:     "smoke",
		TotalTests: 2,
		Passed:     1,
		Failed:     1,
		Suites: []core.TestSuite{{
			Name: "Suite",
			Cases: []core.TestCase{
				{Name: "passes", Classname: "pkg.Suite", Status: core.TestStatusPassed},
				{
					Name: "fails", Classname: "pkg.Suite", Status: core.TestStatusFailed,
					Failure: &core.TestFailure{Message: "boom", StackTrace: "at x"},
				},
			},
		}},
	}
}

func TestStoreThenReadBack(t *testing.T) {
	repo := openRepo(t)
	ctx := context.Background()

	if err := repo.Store(ctx, sampleReport()); err != nil {
		t.Fatalf("storing: %v", err)
	}

	got, err := repo.GetByID(ctx, "report-1")
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	if got.Failed != 1 || len(got.Suites) != 1 {
		t.Errorf("round trip lost data: %+v", got)
	}

	history, err := repo.GetFailureHistory(ctx, "fails", 10)
	if err != nil {
		t.Fatalf("failure history: %v", err)
	}
	if len(history) != 1 {
		t.Errorf("expected 1 failing report for %q, got %d", "fails", len(history))
	}
}

func TestDeleteRemovesReport(t *testing.T) {
	repo := openRepo(t)
	ctx := context.Background()

	if err := repo.Store(ctx, sampleReport()); err != nil {
		t.Fatalf("storing: %v", err)
	}
	if err := repo.Delete(ctx, "report-1"); err != nil {
		t.Fatalf("deleting: %v", err)
	}

	count, err := repo.Count(ctx)
	if err != nil {
		t.Fatalf("counting: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 reports after delete, got %d", count)
	}
}

func TestStoreDuplicateIDFailsCleanly(t *testing.T) {
	repo := openRepo(t)
	ctx := context.Background()

	if err := repo.Store(ctx, sampleReport()); err != nil {
		t.Fatalf("storing: %v", err)
	}
	err := repo.Store(ctx, sampleReport())
	if err == nil {
		t.Fatal("expected an error storing a duplicate report id")
	}

	count, countErr := repo.Count(ctx)
	if countErr != nil {
		t.Fatalf("counting: %v", errors.Join(err, countErr))
	}
	if count != 1 {
		t.Errorf("failed store must roll back, found %d reports", count)
	}
}
