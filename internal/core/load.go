package core

import (
	"encoding/json"
	"fmt"
	"github.com/bmatcuk/doublestar/v4"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Index is the in-memory model. Hierarchy comes from parent_id. Relationships
// are a separate list and are never stored as parent edges.
//
// Methods serialize with Watch. Do not read exported fields from another
// goroutine while Watch is running on this Index.
type Index struct {
	mu sync.Mutex

	Dir string
	// filesDir, when set, is the repo root file listings (lint) read from instead of Dir.
	// The auto-accept trial uses it: its scratch copy holds only .arch.
	filesDir      string
	SchemaVersion int
	Nodes         map[NodeID]*Node
	Order         []NodeID
	Children      map[NodeID][]NodeID
	Roots         []NodeID
	Relationships []Relationship
	ActiveEdges   []Relationship
	Diagnostics   []Diagnostic
	Assignment    *Assignment
	// GroupMax and LevelBudget are the effective view defaults from config.json.
	GroupMax    int
	LevelBudget int
	// Constraints are the valid project rules from config.json, in file order.
	Constraints []Constraint
	// MethodID is the config.json "method" id and StageID the "stage" id, as written (empty
	// when absent). Use ActiveMethod and EffectiveStage for the resolved values.
	MethodID string
	StageID  string
	// DriftIgnore is the config.json drift_ignore globs, added to DefaultDriftIgnore.
	DriftIgnore []string
	// SharedPaths is the config.json shared_paths globs: manifests and lockfiles no node owns that
	// any node may touch. Touching one is recorded as "shared touched", never a violation.
	SharedPaths []string
	// Trunk is the config.json "trunk" branch name used to find a node's commits ("" means
	// main, then master). RepoVerify is the config.json "repo_verify" command list run at a
	// merge commit.
	Trunk      string
	RepoVerify []string
	// ledgerCache holds parsed ledger record files, keyed by path (see readLedgerDirLocked).
	ledgerCache map[string]ledgerCacheEntry
	// Scope is the config.json "scope" ("whole" or "partial"; "whole" when absent or
	// invalid) and Parts the valid "parts" entries in file order (decision 0016).
	Scope string
	Parts []Part
	// ProposalPolicy is config.json "proposal_policy" (decision 0017). Human-set only.
	ProposalPolicy ProposalPolicy
	// DonePolicy is config.json "done_policy" (stage 30). Human-set only.
	DonePolicy DonePolicy

	// staging is set only while stageLocked runs.
	staging *stagingCtx
	// stageWarning carries a non-fatal staging warning out of stageLocked.
	stageWarning string

	userMethods  map[string]*Method
	activeMethod *Method

	indexUnknown      map[string]jsonRaw
	configUnknown     map[string]jsonRaw
	localUnknown      map[string]jsonRaw
	assignmentUnknown map[string]jsonRaw
}

// Open reads a .arch directory. Malformed JSON, an id that does not match its
// filename, or an invalid status fails the whole load. Integrity problems that
// the contract treats as warnings, and a cycle found on disk, are returned on
// the index.
func Open(dir string) (*Index, error) {
	dir = filepath.Clean(dir)
	arch := filepath.Join(dir, ".arch")
	st, err := os.Stat(arch)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s: .arch directory is missing", dir)
	}
	idx := &Index{
		Dir:      dir,
		Nodes:    map[NodeID]*Node{},
		Children: map[NodeID][]NodeID{},
	}
	if err := idx.readIndex(); err != nil {
		return nil, err
	}
	if err := idx.readConfig(); err != nil {
		return nil, err
	}
	if err := idx.readLocal(); err != nil {
		return nil, err
	}
	if err := idx.readMembers(); err != nil {
		return nil, err
	}
	if err := idx.scanOrphans(); err != nil {
		return nil, err
	}
	idx.ensureRelationshipIDs()
	idx.linkHierarchy()
	idx.linkDependencies()
	idx.linkRelationships()
	idx.warnAssignment()
	idx.warnParts()
	return idx, nil
}

func (idx *Index) filesRoot() string {
	if idx.filesDir != "" {
		return idx.filesDir
	}
	return idx.Dir
}

func (idx *Index) arch() string { return filepath.Join(idx.Dir, ".arch") }

func (idx *Index) nodeJSON(id NodeID) string {
	return filepath.Join(idx.arch(), "nodes", string(id)+".json")
}

func (idx *Index) nodeMD(id NodeID) string {
	return filepath.Join(idx.arch(), "nodes", string(id)+".md")
}

func (idx *Index) readIndex() error {
	path := filepath.Join(idx.arch(), "index.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	obj, err := parseObject(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	verRaw, ok := take(obj, "schema_version")
	if !ok {
		return fmt.Errorf("%s: missing schema_version", path)
	}
	ver, err := decodeInt(verRaw)
	if err != nil {
		return fmt.Errorf("%s: schema_version: %w", path, err)
	}
	if ver != schemaVersion {
		return fmt.Errorf("%s: schema_version %d is not supported", path, ver)
	}
	idx.SchemaVersion = ver

	nodesRaw, ok := take(obj, "nodes")
	if !ok {
		return fmt.Errorf("%s: missing nodes", path)
	}
	if !isNull(nodesRaw) {
		var ids []string
		if err := json.Unmarshal(nodesRaw, &ids); err != nil {
			return fmt.Errorf("%s: nodes: %w", path, err)
		}
		seen := map[NodeID]bool{}
		for _, id := range ids {
			nid := NodeID(id)
			if !slugPattern.MatchString(id) {
				return fmt.Errorf("%s: node id %q is not a valid slug", path, id)
			}
			if seen[nid] {
				return fmt.Errorf("%s: lists %s more than once", path, id)
			}
			seen[nid] = true
			idx.Order = append(idx.Order, nid)
		}
	}

	relRaw, ok := take(obj, "relationships")
	if !ok {
		return fmt.Errorf("%s: missing relationships", path)
	}
	if !isNull(relRaw) {
		var items []jsonRaw
		if err := json.Unmarshal(relRaw, &items); err != nil {
			return fmt.Errorf("%s: relationships: %w", path, err)
		}
		for i, item := range items {
			rel, err := decodeRelationship(item)
			if err != nil {
				return fmt.Errorf("%s: relationships[%d]: %w", path, i, err)
			}
			idx.Relationships = append(idx.Relationships, rel)
		}
	}
	if len(obj) > 0 {
		idx.indexUnknown = obj
	}
	return nil
}

func (idx *Index) readConfig() error {
	path := filepath.Join(idx.arch(), "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	obj, err := parseObject(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(obj) > 0 {
		idx.configUnknown = obj
	}
	// The typed keys stay in configUnknown so the file round-trips unchanged.
	idx.GroupMax = idx.configPositiveInt(obj, "group_max", DefaultGroupMax)
	idx.LevelBudget = idx.configPositiveInt(obj, "level_budget", DefaultLevelBudget)
	idx.Constraints = idx.parseConstraints(obj)
	idx.MethodID = strings.TrimSpace(idx.configString(obj, "method"))
	idx.StageID = strings.TrimSpace(idx.configString(obj, "stage"))
	idx.DriftIgnore = nil
	for _, g := range idx.configStringList(obj, "drift_ignore") {
		if !doublestar.ValidatePattern(toSlash(g)) {
			idx.warn("config.json", fmt.Sprintf("drift_ignore: invalid glob %q ignored", g))
			continue
		}
		idx.DriftIgnore = append(idx.DriftIgnore, g)
	}
	idx.SharedPaths = nil
	for _, g := range idx.configStringList(obj, "shared_paths") {
		if !doublestar.ValidatePattern(toSlash(g)) {
			idx.warn("config.json", fmt.Sprintf("shared_paths: invalid glob %q ignored", g))
			continue
		}
		idx.SharedPaths = append(idx.SharedPaths, g)
	}
	idx.Trunk = strings.TrimSpace(idx.configString(obj, "trunk"))
	idx.RepoVerify = idx.configStringList(obj, "repo_verify")
	idx.Scope = ScopeWhole
	if s := strings.TrimSpace(idx.configString(obj, configKeyScope)); s != "" {
		if validScope(s) {
			idx.Scope = s
		} else {
			idx.warn("config.json", fmt.Sprintf("scope %q must be %s or %s; using %s", s, ScopeWhole, ScopePartial, ScopeWhole))
		}
	}
	idx.Parts = idx.parseParts(obj)
	idx.ProposalPolicy = idx.parseProposalPolicy(obj)
	idx.DonePolicy = idx.parseDonePolicy(obj)
	idx.loadMethods()
	return nil
}

// configStringList reads an optional array of non-empty strings. Anything else is
// ignored with a warning.
func (idx *Index) configStringList(obj map[string]jsonRaw, key string) []string {
	raw, ok := obj[key]
	if !ok || isNull(raw) {
		return nil
	}
	var items []string
	if err := json.Unmarshal(raw, &items); err != nil {
		idx.warn("config.json", fmt.Sprintf("%s must be an array of strings; ignoring", key))
		return nil
	}
	var out []string
	for _, it := range items {
		if it = strings.TrimSpace(it); it != "" {
			out = append(out, it)
		}
	}
	return out
}

// configPositiveInt reads a positive integer config value. Missing is the
// default silently. Anything else invalid is the default plus a warning.
func (idx *Index) configPositiveInt(obj map[string]jsonRaw, key string, def int) int {
	raw, ok := obj[key]
	if !ok {
		return def
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil || v <= 0 {
		idx.warn("config.json", fmt.Sprintf("%s must be a positive integer; using default %d", key, def))
		return def
	}
	return v
}

func (idx *Index) readLocal() error {
	path := filepath.Join(idx.arch(), "local.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	obj, err := parseObject(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	raw, ok := take(obj, "assignment")
	if ok && !isNull(raw) {
		as, err := decodeAssignment(raw)
		if err != nil {
			return fmt.Errorf("%s: assignment: %w", path, err)
		}
		idx.Assignment = as
		idx.assignmentUnknown = as.Unknown
	}
	if len(obj) > 0 {
		idx.localUnknown = obj
	}
	return nil
}

func decodeAssignment(raw jsonRaw) (*Assignment, error) {
	obj, err := parseObject(raw)
	if err != nil {
		return nil, err
	}
	idRaw, ok := take(obj, "node_id")
	if !ok {
		return nil, fmt.Errorf("missing node_id")
	}
	id, err := decodeString(idRaw)
	if err != nil || id == "" {
		return nil, fmt.Errorf("node_id must be a non-empty string")
	}
	atRaw, ok := take(obj, "assigned_at")
	if !ok {
		return nil, fmt.Errorf("missing assigned_at")
	}
	at, err := decodeString(atRaw)
	if err != nil || at == "" {
		return nil, fmt.Errorf("assigned_at must be a non-empty string")
	}
	if _, err := time.Parse(time.RFC3339, at); err != nil {
		return nil, fmt.Errorf("assigned_at: %w", err)
	}
	as := &Assignment{NodeID: NodeID(id), AssignedAt: at}
	if len(obj) > 0 {
		as.Unknown = obj
	}
	return as, nil
}

func (idx *Index) readMembers() error {
	for _, id := range idx.Order {
		path := idx.nodeJSON(id)
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			idx.warn(path, fmt.Sprintf("index.json lists %s but %s is missing", id, filepath.Base(path)))
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		node, err := decodeNode(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if node.ID != id {
			return fmt.Errorf("%s: id %q does not match filename", path, node.ID)
		}
		if !slugPattern.MatchString(string(node.ID)) {
			return fmt.Errorf("%s: id %q is not a valid slug", path, node.ID)
		}
		if !validStatus(node.Status) {
			return fmt.Errorf("%s: invalid status %q", path, node.Status)
		}
		if node.ParentID != "" && node.RelationshipID != "" {
			idx.warn(path, fmt.Sprintf("node %s has both parent_id and relationship_id", id))
		}
		mdPath := idx.nodeMD(id)
		md, err := os.ReadFile(mdPath)
		if os.IsNotExist(err) {
			idx.warn(mdPath, fmt.Sprintf("node %s is missing its markdown spec", id))
		} else if err != nil {
			return fmt.Errorf("%s: %w", mdPath, err)
		} else {
			node.Spec = string(md)
		}
		idx.Nodes[id] = node
	}
	return nil
}

func (idx *Index) scanOrphans() error {
	dir := filepath.Join(idx.arch(), "nodes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	listed := map[NodeID]bool{}
	for _, id := range idx.Order {
		listed[id] = true
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, name)
		switch {
		case strings.HasSuffix(name, ".json"):
			id := NodeID(strings.TrimSuffix(name, ".json"))
			if id == "" || listed[id] {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if _, err := decodeNode(data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			idx.warn(path, fmt.Sprintf("%s is not listed in index.json", name))
		case strings.HasSuffix(name, ".md"):
			id := NodeID(strings.TrimSuffix(name, ".md"))
			if id == "" {
				continue
			}
			if _, ok := idx.Nodes[id]; ok {
				continue
			}
			idx.warn(path, fmt.Sprintf("%s has no matching node json", name))
		}
	}
	return nil
}

func (idx *Index) linkHierarchy() {
	idx.Children = map[NodeID][]NodeID{}
	idx.Roots = nil
	dropped := map[NodeID]bool{}
	ids := make([]NodeID, 0, len(idx.Nodes))
	for id := range idx.Nodes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		n := idx.Nodes[id]
		if n.RelationshipID != "" {
			continue
		}
		if n.ParentID == "" {
			continue
		}
		if _, ok := idx.Nodes[n.ParentID]; !ok {
			dropped[id] = true
			idx.warn(idx.nodeJSON(id), fmt.Sprintf("node %s parent_id %q does not exist", id, n.ParentID))
			continue
		}
		if parentEdgeInCycle(idx.Nodes, id) {
			dropped[id] = true
			idx.fail(idx.nodeJSON(id), fmt.Sprintf("hierarchy cycle: %s -> %s", id, n.ParentID))
		}
	}
	for _, id := range ids {
		n := idx.Nodes[id]
		if n.RelationshipID != "" {
			continue
		}
		if n.ParentID == "" || dropped[id] {
			idx.Roots = append(idx.Roots, id)
			continue
		}
		idx.Children[n.ParentID] = append(idx.Children[n.ParentID], id)
	}
	for parent, kids := range idx.Children {
		sort.Slice(kids, func(i, j int) bool { return kids[i] < kids[j] })
		idx.Children[parent] = kids
	}
}

func parentEdgeInCycle(nodes map[NodeID]*Node, id NodeID) bool {
	start := nodes[id]
	if start == nil || start.ParentID == "" {
		return false
	}
	if _, ok := nodes[start.ParentID]; !ok {
		return false
	}
	seen := map[NodeID]bool{id: true}
	cur := start.ParentID
	for {
		if cur == id {
			return true
		}
		if seen[cur] {
			return false
		}
		seen[cur] = true
		n := nodes[cur]
		if n == nil || n.ParentID == "" {
			return false
		}
		if _, ok := nodes[n.ParentID]; !ok {
			return false
		}
		cur = n.ParentID
	}
}

func (idx *Index) linkRelationships() {
	idx.ActiveEdges = nil
	path := filepath.Join(idx.arch(), "index.json")
	for _, rel := range idx.Relationships {
		_, fromOK := idx.Nodes[rel.From]
		_, toOK := idx.Nodes[rel.To]
		if !fromOK || !toOK {
			missing := rel.From
			if fromOK {
				missing = rel.To
			}
			idx.warn(path, fmt.Sprintf("relationship %s -> %s references missing node %s", rel.From, rel.To, missing))
			continue
		}
		if rel.Kind != "" && !validKind(rel.Kind) {
			idx.warn(path, fmt.Sprintf("relationship %s -> %s has unknown kind %q", rel.From, rel.To, rel.Kind))
		}
		idx.ActiveEdges = append(idx.ActiveEdges, rel)
	}
}

func (idx *Index) warnAssignment() {
	if idx.Assignment == nil {
		return
	}
	if _, ok := idx.Nodes[idx.Assignment.NodeID]; ok {
		return
	}
	idx.warn(filepath.Join(idx.arch(), "local.json"),
		fmt.Sprintf("assignment node_id %q does not exist", idx.Assignment.NodeID))
}

func (idx *Index) warn(path, msg string) {
	idx.Diagnostics = append(idx.Diagnostics, Diagnostic{Severity: SeverityWarning, Path: path, Message: msg})
}

func (idx *Index) fail(path, msg string) {
	idx.Diagnostics = append(idx.Diagnostics, Diagnostic{Severity: SeverityError, Path: path, Message: msg})
}

func (idx *Index) reload() error {
	next, err := Open(idx.Dir)
	if err != nil {
		return err
	}
	idx.SchemaVersion = next.SchemaVersion
	idx.Nodes = next.Nodes
	idx.Order = next.Order
	idx.Children = next.Children
	idx.Roots = next.Roots
	idx.Relationships = next.Relationships
	idx.ActiveEdges = next.ActiveEdges
	idx.Diagnostics = next.Diagnostics
	idx.Assignment = next.Assignment
	idx.indexUnknown = next.indexUnknown
	idx.configUnknown = next.configUnknown
	idx.GroupMax = next.GroupMax
	idx.LevelBudget = next.LevelBudget
	idx.Constraints = next.Constraints
	idx.MethodID = next.MethodID
	idx.StageID = next.StageID
	idx.DriftIgnore = next.DriftIgnore
	idx.SharedPaths = next.SharedPaths
	idx.Trunk = next.Trunk
	idx.RepoVerify = next.RepoVerify
	idx.Scope = next.Scope
	idx.Parts = next.Parts
	idx.ProposalPolicy = next.ProposalPolicy
	idx.DonePolicy = next.DonePolicy
	idx.userMethods = next.userMethods
	idx.activeMethod = next.activeMethod
	idx.localUnknown = next.localUnknown
	idx.assignmentUnknown = next.assignmentUnknown
	return nil
}
