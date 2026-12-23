package core

// Check states. A check that examined nothing is never "pass": it is not_configured (there
// was nothing to run) or not_run (there was, and it was not run). Pass stays on the reports
// for older clients and is true only when State is CheckPass.
const (
	CheckPass          = "pass"
	CheckFail          = "fail"
	CheckNotConfigured = "not_configured"
	CheckNotRun        = "not_run"
)
