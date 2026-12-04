package core_test

import (
	"encoding/json"
	"testing"

	"sift/internal/core"
)

func TestReportSurvivesJSONRoundTrip(t *testing.T) {
	in := core.TestReport{
		ID:         "r",
		TotalTests: 1,
		Errored:    1,
		Suites: []core.TestSuite{{
			Cases: []core.TestCase{{
				Name:    "t",
				Status:  core.TestStatusErrored,
				Failure: &core.TestFailure{Message: "m", StackTrace: "s"},
			}},
		}},
	}

	data, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	var out core.TestReport
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decoding: %v", err)
	}

	if len(out.Suites) != 1 || len(out.Suites[0].Cases) != 1 {
		t.Fatalf("suites lost in round trip: %s", data)
	}
	tc := out.Suites[0].Cases[0]
	if tc.Status != core.TestStatusErrored || tc.Failure == nil || tc.Failure.StackTrace != "s" {
		t.Errorf("test case changed in round trip: %+v", tc)
	}
}
