package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Lint severities a method can assign to a rule.
const (
	LintOff      = "off"
	LintAdvisory = "advisory"
	LintEnforced = "enforced"
)

// Lint rule ids (decision 0013).
const (
	RuleLeafImplementation = "leaf-implementation"
	RuleLeafContract       = "leaf-contract"
	RuleSpecPresent        = "spec-present"
	RuleIconSet            = "icon-set"
	RuleEdgeLabel          = "edge-label"
	RuleEdgeKind           = "edge-kind"
	RuleMaxDepth           = "max-depth"
	RuleGlobOverlap        = "glob-overlap"
	RuleOrphanNode         = "orphan-node"
	RuleSiblingIsolated    = "sibling-isolated"
	RuleDependencyCycle    = "dependency-cycle"
	RuleContractChanged    = "contract-changed"
	RuleSharedManifest     = "shared-manifest"
	RuleVerifyRunnable     = "verify-runnable"
	RuleTextStale          = "text-stale"
	RuleVerifyRequires     = "verify-requires"
	RuleMilestoneScope     = "milestone-scope"

	// DefaultMaxDepth is the max-depth rule default (root nodes are depth 0).
	DefaultMaxDepth = 3
)

// LintSetting is a method's setting for one rule: a severity string, or an object
// {"severity", "params"}.
type LintSetting struct {
	Severity string         `json:"severity"`
	Params   map[string]any `json:"params,omitempty"`
}

func (s *LintSetting) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &s.Severity)
	}
	type plain LintSetting
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return fmt.Errorf("%w: lint value must be a severity string or {severity, params}", ErrBadLintRule)
	}
	*s = LintSetting(p)
	return nil
}

func (s LintSetting) MarshalJSON() ([]byte, error) {
	if len(s.Params) == 0 {
		return marshalNoEscape(s.Severity)
	}
	type plain LintSetting
	return marshalNoEscape(plain(s))
}

func (s LintSetting) validate(rule string) error {
	switch s.Severity {
	case LintOff, LintAdvisory, LintEnforced:
	default:
		return fmt.Errorf("%w: %w: %s: severity %q must be off, advisory or enforced", ErrBadMethod, ErrBadLintRule, rule, s.Severity)
	}
	if v, ok := s.Params["max_depth"]; ok && rule == RuleMaxDepth {
		if f, isNum := v.(float64); !isNum || f != float64(int(f)) || f < 0 {
			return fmt.Errorf("%w: %w: %s: max_depth must be a non-negative integer", ErrBadMethod, ErrBadLintRule, rule)
		}
	}
	return nil
}

func (s LintSetting) intParam(key string, def int) int {
	if f, ok := s.Params[key].(float64); ok {
		return int(f)
	}
	return def
}

// LintFinding is one model lint result.
type LintFinding struct {
	Rule           string `json:"rule"`
	Severity       string `json:"severity"`
	NodeID         NodeID `json:"node_id,omitempty"`
	RelationshipID RelID  `json:"relationship_id,omitempty"`
	Message        string `json:"message"`
}

// LintCounts totals findings by severity.
type LintCounts struct {
	Advisory int `json:"advisory"`
	Enforced int `json:"enforced"`
	Total    int `json:"total"`
}

// CheckModelOptions selects what CheckModel runs.
type CheckModelOptions struct {
	// IncludeDrift also runs Drift against idx.Dir. Nil uses the method's
	// check.include_drift; an explicit false turns drift off even when the method enables it.
	IncludeDrift *bool
	// AllRules runs every rule as advisory, ignoring the method's severities.
	AllRules bool
	// Part limits drift's unowned files to that part's include globs.
	Part string
}

// LintResult is the check_model result. OK is false only when an enforced finding exists.
type LintResult struct {
	Method   string        `json:"method"`
	Stage    string        `json:"stage,omitempty"`
	OK       bool          `json:"ok"`
	Findings []LintFinding `json:"findings"`
	Counts   LintCounts    `json:"counts"`
	Drift    *DriftReport  `json:"drift,omitempty"`
	// MethodWarning is set when the method named in config.json is not usable and the
	// result was computed under another method (freeform), so enforced rules are not running.
	MethodWarning string `json:"method_warning,omitempty"`
	// DriftError is set when drift was requested but could not run (for example no git).
	DriftError string `json:"drift_error,omitempty"`
}

type lintRule struct {
	id  string
	run func(idx *Index, set LintSetting, emit func(LintFinding))
}

// lintRules is the fixed registry, in report order.
var lintRules = []lintRule{
	{RuleLeafImplementation, lintLeafImplementation},
	{RuleLeafContract, lintLeafContract},
	{RuleSpecPresent, lintSpecPresent},
	{RuleIconSet, lintIconSet},
	{RuleEdgeLabel, lintEdgeLabel},
	{RuleEdgeKind, lintEdgeKind},
	{RuleMaxDepth, lintMaxDepth},
	{RuleGlobOverlap, lintGlobOverlap},
	{RuleOrphanNode, lintOrphanNode},
	{RuleSiblingIsolated, lintSiblingIsolated},
	{RuleDependencyCycle, lintDependencyCycle},
	{RuleContractChanged, lintContractChanged},
	{RuleSharedManifest, lintSharedManifest},
	{RuleVerifyRunnable, lintVerifyRunnable},
	{RuleTextStale, lintTextStale},
	{RuleVerifyRequires, lintVerifyRequires},
	{RuleMilestoneScope, lintMilestoneScope},
}

// LintRuleIDs lists the rule ids CheckModel knows, in report order.
func LintRuleIDs() []string {
	out := make([]string, len(lintRules))
	for i, r := range lintRules {
		out[i] = r.id
	}
	return out
}

func isLintRule(id string) bool {
	for _, r := range lintRules {
		if r.id == id {
			return true
		}
	}
	return false
}

// CheckModel lints the model under the active method. Findings are ordered by rule, then
// model order. It never mutates anything. Drift failures are reported in DriftError.
func CheckModel(idx *Index, opts CheckModelOptions) (LintResult, error) {
	if idx == nil {
		return LintResult{}, fmt.Errorf("no index")
	}
	idx.mu.Lock()
	m := idx.activeMethodLocked()
	res := LintResult{Method: m.ID, Stage: idx.effectiveStageLocked(), Findings: []LintFinding{}}
	for _, r := range lintRules {
		set := m.Lint[r.id]
		if opts.AllRules {
			set.Severity = LintAdvisory
		}
		if set.Severity != LintAdvisory && set.Severity != LintEnforced {
			continue
		}
		sev := set.Severity
		r.run(idx, set, func(f LintFinding) {
			f.Rule, f.Severity = r.id, sev
			res.Findings = append(res.Findings, f)
		})
	}
	root := idx.Dir
	wantDrift := m.Check.IncludeDrift
	if opts.IncludeDrift != nil {
		wantDrift = *opts.IncludeDrift
	}
	if idx.MethodID != "" && idx.MethodID != m.ID {
		res.MethodWarning = fmt.Sprintf("configured method %q is not usable; checked under %q instead, so its rules are not applied (see warnings)", idx.MethodID, m.ID)
	}
	idx.mu.Unlock()

	for _, f := range res.Findings {
		if f.Severity == LintEnforced {
			res.Counts.Enforced++
		} else {
			res.Counts.Advisory++
		}
	}
	res.Counts.Total = len(res.Findings)
	res.OK = res.Counts.Enforced == 0
	if wantDrift {
		d, err := DriftWith(idx, DriftOptions{Root: root, Part: opts.Part})
		if err != nil {
			res.DriftError = err.Error()
		} else {
			res.Drift = &d
		}
	}
	return res, nil
}

// exemptFromLeafRules reports the node types that carry no implementation or contract.
func exemptFromLeafRules(n *Node) bool {
	switch strings.ToLower(n.Type) {
	case "note", "external":
		return true
	}
	return false
}

func lintLeafImplementation(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil || exemptFromLeafRules(n) || len(idx.Children[id]) > 0 {
			continue
		}
		if len(n.Implementation) == 0 {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("leaf node %s has no implementation globs", id)})
		}
	}
}

func lintLeafContract(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil || exemptFromLeafRules(n) || len(idx.Children[id]) > 0 {
			continue
		}
		if n.Contract.IsEmpty() {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("leaf node %s has no contract", id)})
		}
	}
}

func lintSpecPresent(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, id := range idx.Order {
		if n := idx.Nodes[id]; n != nil && strings.TrimSpace(n.Spec) == "" {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("node %s has no spec", id)})
		}
	}
}

func lintIconSet(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, id := range idx.Order {
		if n := idx.Nodes[id]; n != nil && n.Icon == "" {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("node %s has no icon", id)})
		}
	}
}

func lintEdgeLabel(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, r := range idx.Relationships {
		if strings.TrimSpace(r.Label) == "" {
			emit(LintFinding{RelationshipID: r.ID, Message: fmt.Sprintf("relationship %s -> %s has no label", r.From, r.To)})
		}
	}
}

func lintEdgeKind(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, r := range idx.Relationships {
		if r.Kind == "" {
			emit(LintFinding{RelationshipID: r.ID, Message: fmt.Sprintf("relationship %s -> %s has no kind", r.From, r.To)})
		}
	}
}

func lintMaxDepth(idx *Index, set LintSetting, emit func(LintFinding)) {
	limit := set.intParam("max_depth", DefaultMaxDepth)
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil {
			continue
		}
		depth, seen := 0, map[NodeID]bool{id: true}
		for p := n.ParentID; p != "" && !seen[p]; {
			seen[p] = true
			depth++
			parent := idx.Nodes[p]
			if parent == nil {
				break
			}
			p = parent.ParentID
		}
		if depth > limit {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("node %s is nested %d levels deep (max_depth %d)", id, depth, limit)})
		}
	}
}

func lintGlobOverlap(idx *Index, _ LintSetting, emit func(LintFinding)) {
	reported := map[string]bool{}
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil {
			continue
		}
		for _, g := range n.Implementation {
			sample := globSample(g)
			if sample == "" {
				continue
			}
			owners, err := ownersOfPath(idx, sample)
			if err != nil || len(owners) < 2 || !hasNonNestedPair(idx, owners) {
				continue
			}
			ids := make([]string, len(owners))
			for i, o := range owners {
				ids[i] = string(o)
			}
			key := strings.Join(ids, ",")
			if reported[key] {
				continue
			}
			reported[key] = true
			emit(LintFinding{NodeID: owners[0], Message: fmt.Sprintf("implementation globs of %s overlap (for example %s)", strings.Join(ids, ", "), sample)})
		}
	}
}

// globSample builds one concrete path the glob matches, or "" when it cannot. Wildcards
// become "x", a brace group keeps its first alternative.
func globSample(g string) string {
	g = toSlash(strings.TrimSpace(g))
	if g == "" {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(g); i++ {
		switch c := g[i]; c {
		case '*', '?':
			for i+1 < len(g) && g[i+1] == '*' {
				i++
			}
			b.WriteByte('x')
		case '{':
			end := strings.IndexByte(g[i:], '}')
			if end < 0 {
				return ""
			}
			alt := g[i+1 : i+end]
			if k := strings.IndexByte(alt, ','); k >= 0 {
				alt = alt[:k]
			}
			b.WriteString(globSample(alt))
			i += end
		case '[':
			end := strings.IndexByte(g[i:], ']')
			if end < 0 {
				return ""
			}
			class := g[i+1 : i+end]
			if class == "" || class[0] == '!' || class[0] == '^' {
				b.WriteByte('x')
			} else {
				b.WriteByte(class[0])
			}
			i += end
		default:
			b.WriteByte(c)
		}
	}
	s := b.String()
	if ok, err := doublestar.Match(g, s); err != nil || !ok {
		return ""
	}
	return s
}

func lintOrphanNode(idx *Index, _ LintSetting, emit func(LintFinding)) {
	if len(idx.Order) < 2 {
		return
	}
	linked := map[NodeID]bool{}
	for _, r := range idx.Relationships {
		linked[r.From], linked[r.To] = true, true
	}
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil {
			continue
		}
		for _, d := range n.DependsOn {
			linked[id], linked[d] = true, true
		}
		if n.ParentID != "" {
			linked[id], linked[n.ParentID] = true, true
		}
		if n.RelationshipID != "" {
			linked[id] = true
		}
	}
	for _, id := range idx.Order {
		if n := idx.Nodes[id]; n != nil && !linked[id] && !exemptFromLeafRules(n) {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("node %s has no parent, children, relationships or dependencies", id)})
		}
	}
}

// siblingIsolatedMinGroup is the default smallest group (children of one parent) the
// sibling-isolated rule looks at; a pair with no link between them says little.
const siblingIsolatedMinGroup = 3

// lintSiblingIsolated flags a node that none of its siblings connect to, in a group of at least
// min_siblings (default 3). A link counts when a relationship or depends_on joins the node (or
// anything inside it) to a sibling (or anything inside it). Links that leave the group do not
// count: they are exactly the case this rule is about. A group where no sibling links to another
// is not reported at all. It is a prompt to check, not a claim that
// an edge is missing: a node that truly has no relationship with its siblings should stay
// unconnected rather than gain a redundant edge.
func lintSiblingIsolated(idx *Index, set LintSetting, emit func(LintFinding)) {
	minGroup := set.intParam("min_siblings", siblingIsolatedMinGroup)
	// top returns the child of parent that contains id, or "" when id is outside parent.
	top := func(parent, id NodeID) NodeID {
		seen := map[NodeID]bool{}
		for id != "" && !seen[id] {
			seen[id] = true
			n := idx.Nodes[id]
			if n == nil {
				return ""
			}
			if n.ParentID == parent {
				return id
			}
			id = n.ParentID
		}
		return ""
	}
	parents := map[NodeID]bool{}
	for _, id := range idx.Order {
		if n := idx.Nodes[id]; n != nil && n.RelationshipID == "" {
			parents[n.ParentID] = true
		}
	}
	ordered := make([]NodeID, 0, len(parents))
	for p := range parents {
		ordered = append(ordered, p)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	for _, parent := range ordered {
		var group []NodeID
		for _, id := range idx.Order {
			if n := idx.Nodes[id]; n != nil && n.ParentID == parent && n.RelationshipID == "" && !exemptFromLeafRules(n) {
				group = append(group, id)
			}
		}
		if len(group) < minGroup {
			continue
		}
		linked := map[NodeID]bool{}
		join := func(a, b NodeID) {
			ta, tb := top(parent, a), top(parent, b)
			if ta != "" && tb != "" && ta != tb {
				linked[ta], linked[tb] = true, true
			}
		}
		for _, r := range idx.Relationships {
			join(r.From, r.To)
		}
		for _, id := range idx.Order {
			if n := idx.Nodes[id]; n != nil {
				for _, d := range n.DependsOn {
					join(id, d)
				}
			}
		}
		// A group with no links at all is a list (screens, docs, schemas) more often than a flow;
		// the rule is about the odd one out in a group that is otherwise wired.
		if len(linked) == 0 {
			continue
		}
		for _, id := range group {
			if !linked[id] {
				emit(LintFinding{NodeID: id, Message: fmt.Sprintf("node %s has no relationship with its %d siblings; connect it only if one really exists", id, len(group)-1)})
			}
		}
	}
}

func lintDependencyCycle(idx *Index, _ LintSetting, emit func(LintFinding)) {
	res, err := idx.buildOrderLocked("")
	if err != nil {
		return
	}
	for _, cycle := range res.Cycles {
		if len(cycle) == 0 {
			continue
		}
		ids := make([]string, len(cycle))
		for i, c := range cycle {
			ids[i] = string(c)
		}
		emit(LintFinding{NodeID: cycle[0], Message: fmt.Sprintf("dependency cycle among %s", strings.Join(ids, ", "))})
	}
}

// lintContractChanged flags nodes marked in_progress or done whose contract, or a
// relationship contract they take part in, changed after that status was set.
func lintContractChanged(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if idx.contractChangedLocked(n) {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("contract changed since this node was marked %s; re-check the implementation, then set the status again", n.Status)})
		}
	}
}

// sharedManifestNames are the dependency manifests and lockfiles that several nodes tend to
// edit at once.
var sharedManifestNames = map[string]bool{
	"go.mod": true, "go.sum": true, "go.work": true, "go.work.sum": true,
	"package.json": true, "package-lock.json": true, "pnpm-lock.yaml": true, "yarn.lock": true,
	"bun.lock": true, "bun.lockb": true, "Cargo.toml": true, "Cargo.lock": true,
	"uv.lock": true, "poetry.lock": true,
}

// lintSharedManifest flags dependency manifests and lockfiles claimed by two or more
// non-nested nodes (a parent and its own descendant are fine), unless a node marked shared
// owns them. Unowned manifests are not flagged: they are tooling files covered by
// drift_ignore. It needs git to list files and is silent when git cannot list them.
func lintSharedManifest(idx *Index, _ LintSetting, emit func(LintFinding)) {
	files, err := ProjectFiles(idx.filesRoot())
	if err != nil {
		return
	}
	for _, f := range files {
		if !sharedManifestNames[path.Base(f)] {
			continue
		}
		owners, err := ownersOfPath(idx, f)
		if err != nil {
			continue
		}
		shared := false
		for _, o := range owners {
			if idx.Nodes[o].Shared {
				shared = true
				break
			}
		}
		if shared {
			continue
		}
		switch {
		case len(owners) > 1 && hasNonNestedPair(idx, owners):
			ids := make([]string, len(owners))
			for i, o := range owners {
				ids[i] = string(o)
			}
			emit(LintFinding{NodeID: owners[0], Message: fmt.Sprintf("%s is owned by several nodes (%s); give it to one node with shared: true", f, strings.Join(ids, ", "))})
		}
	}
}

// lintVerifyRunnable flags verify commands whose program cannot be found here (a tool that is
// not installed), so run_verify would report not_runnable. Unset environment variables are
// not flagged: the lint environment is not the verify environment.
func lintVerifyRunnable(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil {
			continue
		}
		for _, c := range n.Verify {
			if reason := missingBinaryReason(idx.Dir, c); reason != "" {
				emit(LintFinding{NodeID: id, Message: fmt.Sprintf("verify command %q is not runnable here: %s", c, reason)})
			}
		}
	}
}

// lintTextStale flags nodes whose spec or contract the ledger says must change (a text_sync
// finding or decision answer) and that have not changed since: the text disagrees with the
// design, and agents will trust it.
func lintTextStale(idx *Index, _ LintSetting, emit func(LintFinding)) {
	stale, err := idx.textStaleAllLocked()
	if err != nil {
		return
	}
	for _, id := range idx.Order {
		if ids := stale[id]; len(ids) > 0 {
			emit(LintFinding{NodeID: id, Message: fmt.Sprintf("the text of %s disagrees with the design (see ledger %s): update its spec or contract", id, strings.Join(ids, ", "))})
		}
	}
}

// lintVerifyRequires flags verify commands that use a program or read an environment variable
// the node does not list in requires, so a run on a machine without it is reported as
// not_runnable with the reason instead of a confusing failure. One finding per node.
func lintVerifyRequires(idx *Index, _ LintSetting, emit func(LintFinding)) {
	allowed := map[string]bool{}
	for _, k := range verifyEnvAllow {
		allowed[k] = true
	}
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil || len(n.Verify) == 0 {
			continue
		}
		tools, env := map[string]bool{}, map[string]bool{}
		if n.Requires != nil {
			for _, t := range n.Requires.Tools {
				tools[t] = true
			}
			for _, e := range n.Requires.Env {
				env[e] = true
			}
		}
		missingTools, missingEnv := map[string]bool{}, map[string]bool{}
		for _, c := range n.Verify {
			for _, seg := range segmentSplit.Split(c, -1) {
				if w := firstCommandWord(seg); w != "" && !shellBuiltinsAndKeywords[w] && !strings.ContainsRune(w, '/') && !tools[w] {
					missingTools[w] = true
				}
			}
			for _, e := range referencedEnv(c) {
				if !env[e] && !allowed[e] {
					missingEnv[e] = true
				}
			}
		}
		if len(missingTools) == 0 && len(missingEnv) == 0 {
			continue
		}
		var parts []string
		if len(missingTools) > 0 {
			parts = append(parts, "tools "+strings.Join(sortedKeys(missingTools), ", "))
		}
		if len(missingEnv) > 0 {
			parts = append(parts, "environment variables "+strings.Join(sortedKeys(missingEnv), ", "))
		}
		emit(LintFinding{NodeID: id, Message: "verify uses " + strings.Join(parts, " and ") + " that the node does not list in requires; declare them so a missing one is reported as not_runnable with the reason"})
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// lintMilestoneScope flags a milestone scope glob that the node's own scope does not cover. A
// milestone narrows a node; globs outside it would judge evidence against files the node does
// not own. The test is on the glob text (a node glob that matches the milestone glob as a
// path, or equals it), so it can miss a cover that only holds for the files and flags a
// narrower glob only when the text differs from every node glob.
func lintMilestoneScope(idx *Index, _ LintSetting, emit func(LintFinding)) {
	for _, id := range idx.Order {
		n := idx.Nodes[id]
		if n == nil {
			continue
		}
		scope := EffectiveScope(n)
		for _, m := range n.Milestones {
			var outside []string
			for _, g := range m.Scope {
				covered := false
				for _, ng := range scope {
					if ng == g {
						covered = true
						break
					}
					if ok, err := doublestar.Match(toSlash(ng), g); err == nil && ok {
						covered = true
						break
					}
				}
				if !covered {
					outside = append(outside, g)
				}
			}
			if len(outside) > 0 {
				emit(LintFinding{NodeID: id, Message: fmt.Sprintf("milestone %s scope %s is not covered by the node's scope; a milestone narrows the node, so widen the node's scope or change the milestone's", m.ID, strings.Join(outside, ", "))})
			}
		}
	}
}
