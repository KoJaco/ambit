package httpapi

import (
	"net/http"

	"github.com/KoJaco/ambit/internal/core"
)

// getReadiness serves what the ledger says about one node: evidence lines with their commit,
// staleness and acknowledgements. It reads the checkout the server runs in; it runs nothing.
func getReadiness(idx *core.Index) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rd, err := idx.Readiness(core.ReadinessOptions{Root: idx.Dir, NodeID: core.NodeID(r.PathValue("id")), Base: r.URL.Query().Get("base")})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, rd)
	}
}
