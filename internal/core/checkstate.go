package core

// Check states. A check that examined nothing is never "pass": it is not_configured (there
// was nothing to run) or not_run (there was, and it was not run). Pass stays on the reports
// for older clients and is true only when State is CheckPass, except on DoneReport where it
// keeps meaning "no problems found" (see DoneReport.State for the evidence level).
const (
	CheckPass          = "pass"
	CheckFail          = "fail"
	CheckNotConfigured = "not_configured"
	CheckNotRun        = "not_run"
)

// DoneCheck is one sub-check of check_done and the state it reached.
type DoneCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}
