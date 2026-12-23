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
	// DoneBlockers maps each node awaiting review to why done would be refused. A node
	// missing from it would pass the gate.
	DoneBlockers map[core.NodeID][]string `json:"done_blockers"`
	// TextStale maps each node whose spec or contract disagrees with a recorded finding or
	// decision to the ledger records saying so.
	TextStale map[core.NodeID][]string `json:"text_stale"`
	// AgentClosed lists findings an agent was handed and has closed, with what it did.
	AgentClosed []core.AgentClosedFinding `json:"agent_closed"`
}

// getFindings serves GET /findings: every open finding and unanswered decision, for the inbox.
func getFindings(idx *core.Index) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, d, err := idx.OpenLedgerItems()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		blockers, err := idx.DoneBlockers()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		stale, err := idx.TextStaleAll()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		closed, err := idx.AgentClosedFindings()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, findingsBody{Findings: f, Decisions: d, DoneBlockers: blockers, TextStale: stale, AgentClosed: closed})
	}
}

// ledgerPostKinds are the kinds a client may append through the API. Overrides are written by
// PATCH /nodes/{id} with an override reason, and observations (verify, edge, scope and the
// like) only by ambit itself (run_verify, check_dependents, `ambit ledger observe`) or the CI
// command, never posted here: anyone who can reach localhost can post here, so it must not
// be able to mint passing verify evidence. Renames are written by ambit when a rename applies.
var ledgerPostKinds = map[core.LedgerKind]bool{
	core.LedgerReview: true, core.LedgerFinding: true, core.LedgerFindingStatus: true,
	core.LedgerDecision: true, core.LedgerDecisionAnswer: true, core.LedgerChangeNote: true,
	core.LedgerClaim: true, core.LedgerMerge: true, core.LedgerAmendment: true, core.LedgerAcknowledge: true,
	core.LedgerReport: true, core.LedgerChangeRequest: true, core.LedgerRequestStatus: true, core.LedgerContractConfirm: true,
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

type promoteBody struct {
	RecordID  string `json:"record_id"`
	Path      string `json:"path"`
	Overwrite bool   `json:"overwrite"`
}

// postPromote serves POST /ledger/promote: a human writes a report's body to one of its node's
// deliverable paths. It is a human action; overwrite is allowed here and not over MCP.
func postPromote(idx *core.Index) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body promoteBody
		if err := decodeJSON(r, &body); err != nil {
			writeBadRequest(w, err)
			return
		}
		rec, err := idx.PromoteReport(core.PromoteOptions{ReportID: body.RecordID, Path: body.Path, Overwrite: body.Overwrite, By: "ui", Actor: "human", Role: "human"})
		if err != nil {
			writeAPIError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, rec)
	}
}
