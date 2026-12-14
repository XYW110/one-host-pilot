package ohpd

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"one-host-pilot/backend/internal/protocol"
)

func TestRuntimeIndex(t *testing.T) {
	const path = "/api/v1/search/runtimes"
	srv, store, now := newTestServer(t, time.Minute, 2*time.Minute)
	registerTestHost(t, srv, "sg-01", "SG")
	store.inventories["sg-01"] = &memInventory{
		DockerContainers: []protocol.ProbeDockerContainer{{ID: "abc", Name: "cache", RecentLogs: []string{"not-for-search"}}},
		SystemdUnits:     []protocol.ProbeSystemdUnit{{Name: "cache.service", Description: "not-for-search"}},
	}
	read := func() []RuntimeIndexItem {
		t.Helper()
		resp := doJSONReq(t, srv, http.MethodGet, path, nil, nil)
		var items []RuntimeIndexItem
		if resp.Code != http.StatusOK || strings.Contains(resp.Body.String(), "not-for-search") || json.Unmarshal(resp.Body.Bytes(), &items) != nil || items == nil {
			t.Fatalf("unexpected runtime index response: %s", resp.Body)
		}
		return items
	}
	if items := read(); len(items) != 2 {
		t.Fatalf("missing enabled inventory: %+v", items)
	}
	for _, plugin := range []string{"systemd", "docker"} {
		if _, err := store.SetPluginEnabled(context.Background(), plugin, false, "admin", *now); err != nil {
			t.Fatal(err)
		}
		items := read()
		if plugin == "systemd" && (len(items) != 1 || items[0].ID != "abc" || items[0].HostID != "sg-01") || plugin == "docker" && len(items) != 0 {
			t.Fatalf("unexpected index after disabling %s: %+v", plugin, items)
		}
	}
	if res := doJSONReq(t, srv.ProbeOnlyHandler(), http.MethodGet, path, nil, nil); res.Code != http.StatusNotFound {
		t.Fatalf("probe endpoint status: %d", res.Code)
	}
	cfg := DefaultConfig()
	cfg.AdminKey = "ohp_test_search_admin_key"
	if res := doJSONReq(t, NewServer(cfg, store), http.MethodGet, path, nil, nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated endpoint status: %d", res.Code)
	}
}
