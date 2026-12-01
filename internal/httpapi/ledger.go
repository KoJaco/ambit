package httpapi

import (
	"net/http"

	"github.com/KoJaco/ambit/internal/core"
)

type ledgerBody struct {
	Records []core.LedgerRecord `json:"records"`
	Summary *core.LedgerSummary `json:"summary,omitempty"`
}

// getLedger serves GET /ledger[?node=<id>]: the node's records and summary, or all records.
func getLedger(idx *core.Index) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node := core.NodeID(r.URL.Query().Get("node"))
		recs, err := idx.ReadLedger(node)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		out := ledgerBody{Records: recs}
		if node != "" && node != core.LedgerProject {
			sum, err := idx.LedgerSummaryFor(node)
			if err != nil {
				writeAPIError(w, err)
				return
			}
			out.Summary = &sum
		}
		writeJSON(w, http.StatusOK, out)
	}
}

type findingsBody struct {
	Findings  []core.LedgerFindingView  `json:"findings"`
	Decisions []core.LedgerDecisionView `json:"decisions"`
}

// getFindings serves GET /findings: every open finding and unanswered decision, for the inbox.
func getFindings(idx *core.Index) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, d, err := idx.OpenLedgerItems()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, findingsBody{Findings: f, Decisions: d})
	}
}

// ledgerPostKinds are the kinds a client may append through the API. Overrides are written by
// PATCH /nodes/{id} with an override reason, never directly.
var ledgerPostKinds = map[core.LedgerKind]bool{
	core.LedgerReview: true, core.LedgerFinding: true, core.LedgerFindingStatus: true, core.LedgerVerifyRun: true,
	core.LedgerDecision: true, core.LedgerDecisionAnswer: true, core.LedgerChangeNote: true,
}

func postLedger(idx *core.Index) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind := core.LedgerKind(r.PathValue("kind"))
		if !ledgerPostKinds[kind] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown or unsupported ledger kind " + string(kind)})
			return
		}
		var rec core.LedgerRecord
		if err := decodeJSON(r, &rec); err != nil {
			writeBadRequest(w, err)
			return
		}
		rec.Kind = kind
		out, err := idx.AppendLedger(rec)
		if err != nil {
			writeAPIError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, out)
	}
}
