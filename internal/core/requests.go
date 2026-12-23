package core

import (
	"fmt"
	"sort"
	"strings"
)

// Change request statuses. A request is open until someone accepts or declines it; done and
// declined are final.
const (
	RequestOpen     = "open"
	RequestAccepted = "accepted"
	RequestDeclined = "declined"
	RequestDone     = "done"
)

// RequestView is a change request with its latest status folded in.
type RequestView struct {
	ID           string   `json:"id"`
	From         NodeID   `json:"from"`
	To           NodeID   `json:"to"`
	Text         string   `json:"text"`
	Paths        []string `json:"paths,omitempty"`
	BlocksSource bool     `json:"blocks_source,omitempty"`
	At           string   `json:"at"`
	Actor        string   `json:"actor,omitempty"`
	Status       string   `json:"status"`
	Reason       string   `json:"reason,omitempty"`
	Commit       string   `json:"commit,omitempty"`
}

// Closed reports whether the request no longer waits on anyone.
func (v RequestView) Closed() bool { return v.Status == RequestDone || v.Status == RequestDeclined }

// foldRequest finds a change request in records (ordered by time) and its current status.
func foldRequest(all []LedgerRecord, id string) (LedgerRecord, string, bool) {
	var req LedgerRecord
	found := false
	cur := RequestOpen
	for _, r := range all {
		switch {
		case r.Kind == LedgerChangeRequest && r.ID == id:
			req, found = r, true
		case r.Kind == LedgerRequestStatus && r.Ref == id:
			cur = r.Status
		}
	}
	return req, cur, found
}

func requestTransition(cur, next string) error {
	if cur == RequestDone || cur == RequestDeclined {
		return fmt.Errorf("%w: the request is already %s", ErrLedger, cur)
	}
	if cur == RequestAccepted && next == RequestAccepted {
		return fmt.Errorf("%w: the request is already accepted", ErrLedger)
	}
	return nil
}

func requestViews(all []LedgerRecord) []RequestView {
	byID := map[string]*RequestView{}
	var order []string
	for _, r := range all {
		switch r.Kind {
		case LedgerChangeRequest:
			byID[r.ID] = &RequestView{ID: r.ID, From: r.From, To: r.To, Text: r.Text, Paths: r.Paths, BlocksSource: r.BlocksSource, At: r.At, Actor: r.Actor, Status: RequestOpen}
			order = append(order, r.ID)
		case LedgerRequestStatus:
			if v := byID[r.Ref]; v != nil {
				v.Status, v.Reason = r.Status, r.Reason
				if r.Commit != "" {
					v.Commit = r.Commit
				}
			}
		}
	}
	out := make([]RequestView, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out
}

// Requests lists every change request, oldest first, with its current status.
func (idx *Index) Requests() ([]RequestView, error) {
	all, err := idx.ReadLedger("")
	if err != nil {
		return nil, err
	}
	return requestViews(all), nil
}

// RequestsFor splits the requests for a node into those waiting on it (in) and those it filed
// (out), newest status first not implied: oldest first, like the ledger.
func (idx *Index) RequestsFor(id NodeID) (in, out []RequestView, err error) {
	all, err := idx.Requests()
	if err != nil {
		return nil, nil, err
	}
	for _, v := range all {
		if v.To == id {
			in = append(in, v)
		}
		if v.From == id {
			out = append(out, v)
		}
	}
	sort.SliceStable(in, func(i, j int) bool { return in[i].At < in[j].At })
	return in, out, nil
}

// openOnly keeps the requests still waiting (open or accepted).
func openOnly(vs []RequestView) []RequestView {
	var out []RequestView
	for _, v := range vs {
		if !v.Closed() {
			out = append(out, v)
		}
	}
	return out
}

func appendUniqueNode(list []NodeID, id NodeID) []NodeID {
	for _, x := range list {
		if x == id {
			return list
		}
	}
	return append(list, id)
}

// openRequestsByTargetLocked groups the unfinished requests by the node they ask.
func (idx *Index) openRequestsByTargetLocked() map[NodeID][]RequestView {
	out := map[NodeID][]RequestView{}
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return out
	}
	for _, v := range requestViews(all) {
		if !v.Closed() {
			out[v.To] = append(out[v.To], v)
		}
	}
	return out
}

// writeRequestsSection adds what other nodes asked of this one and what it asked of them.
func (idx *Index) writeRequestsSection(b *strings.Builder, id NodeID) {
	all, err := idx.readLedgerLocked("")
	if err != nil {
		return
	}
	var in, out []RequestView
	for _, v := range requestViews(all) {
		if v.Closed() {
			continue
		}
		if v.To == id {
			in = append(in, v)
		}
		if v.From == id {
			out = append(out, v)
		}
	}
	if len(in) > 0 {
		b.WriteString("Requests from other nodes (advisory unless the architect accepted them; do the accepted ones, then resolve_change_request done with the commit):\n")
		for _, v := range in {
			fmt.Fprintf(b, "  - %s from %s [%s]: %s", v.ID, v.From, v.Status, v.Text)
			if len(v.Paths) > 0 {
				fmt.Fprintf(b, " (paths: %s)", strings.Join(v.Paths, ", "))
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	if len(out) > 0 {
		b.WriteString("Your open requests to other nodes:\n")
		for _, v := range out {
			block := ""
			if v.BlocksSource {
				block = " (you are waiting on this)"
			}
			fmt.Fprintf(b, "  - %s to %s [%s]: %s%s\n", v.ID, v.To, v.Status, v.Text, block)
		}
		b.WriteByte('\n')
	}
}
