package ohpd

import (
	"context"
	"net/http"
)

// RuntimeIndexItem contains only what the command palette needs to find an
// object and link to it. Never return logs, command lines or full inventories.
type RuntimeIndexItem struct {
	HostID string `json:"hostId"`
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Name   string `json:"name"`
}

func (s *Server) handleRuntimeIndex(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListRuntimeIndex(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load runtime index")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, items)
}

// Resolve enabled plugins and read the last reported inventory in one query.
// Searches are performed locally; opening search never contacts a managed host.
func (s *PGStore) ListRuntimeIndex(ctx context.Context) ([]RuntimeIndexItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT inv.host_id, p.id, COALESCE(item->>'id', ''), item->>'name'
		FROM host_inventory_snapshots inv
		JOIN plugin_configs p ON p.enabled AND p.id IN ('docker', 'systemd')
		CROSS JOIN LATERAL jsonb_array_elements(NULLIF(
			CASE p.id WHEN 'docker' THEN inv.docker_containers_json ELSE inv.systemd_units_json END,
			'null'::jsonb
		)) AS item
		WHERE item->>'name' <> ''
		ORDER BY inv.host_id, p.id, item->>'name'
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RuntimeIndexItem, 0)
	for rows.Next() {
		var item RuntimeIndexItem
		if err := rows.Scan(&item.HostID, &item.Kind, &item.ID, &item.Name); err != nil {
			return nil, err
		}
		if item.Kind == "systemd" {
			item.ID = item.Name
		} else {
			item.ID = dockerObjectID(item.HostID, item.ID, item.Name)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
