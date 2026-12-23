package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// mcpMode selects how `ambit init` wires up the MCP server config.
type mcpMode int

const (
	mcpLocal mcpMode = iota // command "ambit"
	mcpNpx                  // command "npx -y @kojaco/ambit"
	mcpSkip                 // write nothing
)

func ambitMCPEntry(npx bool) map[string]any {
	if npx {
		return map[string]any{"command": "npx", "args": []string{"-y", "@kojaco/ambit", "mcp"}}
	}
	return map[string]any{"command": "ambit", "args": []string{"mcp"}}
}

// mergeMCPConfig adds mcpServers.ambit to the JSON in existing (nil/empty creates a new
// document). Other servers and top-level keys are preserved; an existing ambit entry is
// never overwritten. changed is false when nothing needed adding.
func mergeMCPConfig(existing []byte, npx bool) (out []byte, changed bool, err error) {
	doc := map[string]any{}
	if len(bytes.TrimSpace(existing)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(existing))
		dec.UseNumber() // keep large integers and exact number text intact
		if err := dec.Decode(&doc); err != nil {
			return nil, false, fmt.Errorf("existing file is not valid JSON: %w", err)
		}
		if doc == nil {
			return nil, false, fmt.Errorf("existing file is not a JSON object")
		}
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		if _, present := doc["mcpServers"]; present && doc["mcpServers"] != nil {
			return nil, false, fmt.Errorf("mcpServers is not an object")
		}
		servers = map[string]any{}
	}
	if _, has := servers["ambit"]; has {
		return existing, false, nil
	}
	servers["ambit"] = ambitMCPEntry(npx)
	doc["mcpServers"] = servers
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, false, err
	}
	return buf.Bytes(), true, nil
}

// writeFileAtomic writes data to a temp file beside path and renames it over path, keeping the
// mode of an existing file (0o644 for a new one).
func writeFileAtomic(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// writeMCPConfigs creates or merges .mcp.json in dir, and .cursor/mcp.json when .cursor/
// exists. It returns human-readable status lines; failures are reported, not fatal.
func writeMCPConfigs(dir string, npx bool) []string {
	targets := []string{".mcp.json"}
	if st, err := os.Stat(filepath.Join(dir, ".cursor")); err == nil && st.IsDir() {
		targets = append(targets, filepath.Join(".cursor", "mcp.json"))
	}
	var lines []string
	for _, rel := range targets {
		path := filepath.Join(dir, rel)
		existing, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			lines = append(lines, fmt.Sprintf("mcp: could not read %s: %v", rel, err))
			continue
		}
		out, changed, err := mergeMCPConfig(existing, npx)
		if err != nil {
			lines = append(lines, fmt.Sprintf("mcp: left %s unchanged: %v", rel, err))
			continue
		}
		if !changed {
			lines = append(lines, fmt.Sprintf("mcp: %s already configures ambit (unchanged)", rel))
			continue
		}
		if err := writeFileAtomic(path, out); err != nil {
			lines = append(lines, fmt.Sprintf("mcp: could not write %s: %v", rel, err))
			continue
		}
		lines = append(lines, fmt.Sprintf("mcp: configured ambit in %s", rel))
	}
	return lines
}

// scopedMCPSnippet is the .mcp.json fragment for a subagent confined to one node.
func scopedMCPSnippet(node, actor string, npx bool) ([]byte, error) {
	entry := ambitMCPEntry(npx)
	args := append(entry["args"].([]string), "--node", node)
	if actor != "" {
		args = append(args, "--actor", actor)
	}
	entry["args"] = args
	doc := map[string]any{"mcpServers": map[string]any{"ambit-" + node: entry}}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const mcpConfigUsage = "usage: ambit mcp-config --node ID [--actor NAME] [--npx]\n"

// cmdMCPConfig prints the MCP server entry that confines a subagent to one node.
func cmdMCPConfig(args []string, stdout, stderr io.Writer) int {
	var node, actor string
	npx := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--node", "--actor":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				fmt.Fprint(stderr, mcpConfigUsage)
				return 1
			}
			if args[i] == "--node" {
				node = args[i+1]
			} else {
				actor = args[i+1]
			}
			i++
		case "--npx":
			npx = true
		default:
			fmt.Fprint(stderr, mcpConfigUsage)
			return 1
		}
	}
	if node == "" {
		fmt.Fprint(stderr, mcpConfigUsage)
		return 1
	}
	out, err := scopedMCPSnippet(node, actor, npx)
	if err != nil {
		fmt.Fprintf(stderr, "ambit mcp-config: %v\n", err)
		return 1
	}
	_, _ = stdout.Write(out)
	return 0
}
