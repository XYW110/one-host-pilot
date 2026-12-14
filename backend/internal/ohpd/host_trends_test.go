package ohpd

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"one-host-pilot/backend/internal/protocol"
)

func TestHostTrends(t *testing.T) {
	const path = "/api/v1/monitoring/host-trends"
	srv, store, clock := newTestServer(t, 120*time.Second, 180*time.Second)
	registerTestHost(t, srv, "first", "First")
	registerTestHost(t, srv, "second", "Second")
	for i := 0; i < 26; i++ {
		store.snapshots["first"] = append(store.snapshots["first"], memMetricSnapshot{
			CollectedAt: clock.Add(time.Duration(i) * time.Second),
			Metrics:     protocol.ProbeMetrics{CPUPct: protocol.Float64Ptr(float64(i))},
		})
	}
	store.snapshots["second"] = []memMetricSnapshot{{CollectedAt: *clock, IsRepeatedSample: true}}

	res := doJSONReq(t, srv, http.MethodGet, path, nil, nil)
	var trends map[string][]protocol.HostTrendPoint
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &trends) != nil {
		t.Fatalf("unexpected response: %d %s", res.Code, res.Body)
	}
	points := trends["first"]
	if len(points) != 24 || points[0].CPUPct == nil || *points[0].CPUPct != 2 ||
		points[23].CPUPct == nil || *points[23].CPUPct != 25 || points[0].MemPct != nil {
		t.Fatalf("unexpected trend: %+v", points)
	}
	if p := trends["second"]; len(p) != 1 || !p[0].IsRepeated || p[0].CPUPct != nil {
		t.Fatalf("repeated/missing sample lost: %+v", p)
	}
	if res := doJSONReq(t, srv.ProbeOnlyHandler(), http.MethodGet, path, nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("probe endpoint status: %d", res.Code)
	}
	if _, err := store.SetPluginEnabled(context.Background(), "monitoring", false, "admin", *clock); err != nil {
		t.Fatal(err)
	}
	if res := doJSONReq(t, srv, http.MethodGet, path, nil, nil); res.Code != http.StatusForbidden {
		t.Fatalf("disabled monitoring status: %d", res.Code)
	}
}
