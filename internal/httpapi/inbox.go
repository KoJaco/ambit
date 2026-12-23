package httpapi

import (
	"net/http"

	"github.com/KoJaco/ambit/internal/core"
)

// getInbox serves GET /inbox?assignee=human|agent&node=<id>: everything waiting on a person or
// an agent, most blocking first. The MCP list_inbox tool returns the same rows.
func getInbox(idx *core.Index) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := idx.Inbox(core.InboxOptions{Assignee: r.URL.Query().Get("assignee"), NodeID: core.NodeID(r.URL.Query().Get("node"))})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
	}
}
