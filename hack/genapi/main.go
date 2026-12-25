// Command genapi turns the API definition Proxmox publishes for its API viewer into
// internal/api/schema.json.gz and docs/reference/api-calls.md.
//
//	go run ./hack/genapi -version 9.3.1
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/Ken501/proxmox-mcp-server/internal/api"
)

const source = "https://pve.proxmox.com/pve-docs/api-viewer/apidoc.js"

type node struct {
	Path     string          `json:"path"`
	Children []node          `json:"children"`
	Info     map[string]info `json:"info"`
}

type info struct {
	AllowToken  int             `json:"allowtoken"`
	Description string          `json:"description"`
	Permissions json.RawMessage `json:"permissions"`
	Parameters  parameters      `json:"parameters"`
}

// parameters holds a call's parameters directly, or splits them: allOf parts apply
// together, and oneOf has a part per type of what the call works on, such as a storage.
type parameters struct {
	Properties map[string]property `json:"properties"`
	AllOf      []parameters        `json:"allOf"`
	OneOf      []parameters        `json:"oneOf"`
	Variant    string              `json:"instance-type"`
	TypeName   string              `json:"type-property"`
	TypeSchema property            `json:"type-property-schema"`
}

// typeName is the parameter that selects a oneOf part.
func (p parameters) typeName() string {
	for _, part := range p.AllOf {
		if name := part.typeName(); name != "" {
			return name
		}
	}
	return p.TypeName
}

// flatten joins the parts into one set. A parameter that only some types have is optional,
// and its description names those types.
func (p parameters) flatten() map[string]property {
	out := map[string]property{}
	maps.Copy(out, p.Properties)
	for _, part := range p.AllOf {
		maps.Copy(out, part.flatten())
	}
	variants := map[string][]string{}
	required := map[string]int{}
	for _, part := range p.OneOf {
		for name, q := range part.flatten() {
			variants[name] = append(variants[name], part.Variant)
			if !truthy(q.Optional) {
				required[name]++
			}
			if old, ok := out[name]; ok {
				for _, v := range q.Enum {
					if !slices.Contains(old.Enum, v) {
						old.Enum = append(old.Enum, v)
					}
				}
				q = old
			}
			out[name] = q
		}
	}
	for name, types := range variants {
		q := out[name]
		if required[name] < len(p.OneOf) {
			q.Optional = 1.0
		}
		if len(types) < len(p.OneOf) {
			q.Description = strings.TrimSpace(q.Description) + " Only for: " + strings.Join(types, ", ") + "."
		}
		out[name] = q
	}
	if p.TypeName != "" {
		out[p.TypeName] = p.TypeSchema
	}
	return out
}

type property struct {
	Type        string          `json:"type"`
	Description string          `json:"description"`
	Optional    any             `json:"optional"`
	Enum        []any           `json:"enum"`
	Default     any             `json:"default"`
	Minimum     any             `json:"minimum"`
	Maximum     any             `json:"maximum"`
	TypeText    string          `json:"typetext"`
	Format      json.RawMessage `json:"format"`
	Sensitive   int             `json:"sensitive"`
	Requires    json.RawMessage `json:"requires"`
	OneOf       []property      `json:"oneOf"`
	Types       []string        `json:"instance-types"`
}

// flatten describes a parameter that differs by type with what all of them share.
func (p property) flatten() property {
	if len(p.OneOf) == 0 {
		return p
	}
	out := p.OneOf[0]
	out.Enum = nil
	var notes []string
	for _, q := range p.OneOf {
		if q.Description != "" {
			notes = append(notes, strings.Join(q.Types, ", ")+": "+strings.TrimSpace(q.Description))
		}
	}
	out.Description = strings.Join(append([]string{strings.TrimSpace(p.Description)}, notes...), " ")
	return out
}

func main() {
	log.SetFlags(0)
	file := flag.String("file", "", "read apidoc.js from this file instead of downloading it")
	version := flag.String("version", "", "Proxmox VE version the definition describes")
	docsOnly := flag.Bool("docs", false, "only write the docs, from the committed schema")
	flag.Parse()

	if !*docsOnly {
		if *version == "" {
			log.Fatal("-version is required")
		}
		raw, err := read(*file)
		if err != nil {
			log.Fatal(err)
		}
		schema, err := convert(raw, *version)
		if err != nil {
			log.Fatal(err)
		}
		if err := writeSchema(schema); err != nil {
			log.Fatal(err)
		}
		writeDocs(schema)
		return
	}
	catalog, err := api.Load()
	if err != nil {
		log.Fatal(err)
	}
	writeDocs(catalog.Schema())
}

func read(file string) ([]byte, error) {
	if file != "" {
		return os.ReadFile(file) //nolint:gosec // a developer tool reading the file it is told to
	}
	resp, err := http.Get(source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", source, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func convert(raw []byte, version string) (api.Schema, error) {
	start := bytes.Index(raw, []byte("apiSchema = ["))
	if start < 0 {
		return api.Schema{}, fmt.Errorf("no apiSchema in the API definition")
	}
	var roots []node
	// The decoder stops at the end of the array; the rest of the file is JavaScript.
	if err := json.NewDecoder(bytes.NewReader(raw[start+len("apiSchema = "):])).Decode(&roots); err != nil {
		return api.Schema{}, err
	}
	schema := api.Schema{Version: version}
	var walk func([]node)
	walk = func(nodes []node) {
		for _, n := range nodes {
			for method, i := range n.Info {
				e := api.Endpoint{
					Method: method, Path: n.Path, Description: strings.TrimSpace(i.Description),
					Permissions: permissions(i.Permissions), NoToken: i.AllowToken == 0 || len(i.Permissions) == 0,
					Params: map[string]api.Param{},
				}
				for name, p := range i.Parameters.flatten() {
					if name == i.Parameters.typeName() && strings.Contains(n.Path, "{") {
						p.Optional = 1.0 // Proxmox knows the type of what exists already
					}
					p = p.flatten()
					e.Params[name] = api.Param{
						Type: p.Type, Description: strings.TrimSpace(p.Description), Required: !truthy(p.Optional), Enum: p.Enum,
						Default: p.Default, Minimum: number(p.Minimum), Maximum: number(p.Maximum),
						Format: format(p), URLEncoded: string(p.Format) == `"urlencoded"`, Sensitive: p.Sensitive == 1 || name == "password",
					}
				}
				schema.Endpoints = append(schema.Endpoints, e)
			}
			walk(n.Children)
		}
	}
	walk(roots)
	order := []string{"GET", "POST", "PUT", "DELETE"}
	slices.SortFunc(schema.Endpoints, func(a, b api.Endpoint) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return slices.Index(order, a.Method) - slices.Index(order, b.Method)
	})
	return schema, nil
}

func truthy(v any) bool {
	switch v := v.(type) {
	case float64:
		return v != 0
	case string:
		return v != "" && v != "0"
	case bool:
		return v
	}
	return false
}

func number(v any) *float64 {
	switch v := v.(type) {
	case float64:
		return &v
	case string:
		var f float64
		if _, err := fmt.Sscanf(v, "%g", &f); err == nil {
			return &f
		}
	}
	return nil
}

// format keeps the type text only where it says more than the type, enum and range do.
func format(p property) string {
	t := strings.TrimSpace(p.TypeText)
	if len(p.Enum) > 0 || p.Type == "integer" || p.Type == "number" || p.Type == "boolean" || t == "<string>" || t == "<array>" {
		return ""
	}
	return t
}

// permissions renders the API's permission check as text.
func permissions(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "only root@pam logged in with a password; API tokens can't"
	}
	var p struct {
		User        string `json:"user"`
		Description string `json:"description"`
		Check       []any  `json:"check"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		log.Fatalf("permissions %s: %v", raw, err)
	}
	var parts []string
	if len(p.Check) > 0 {
		parts = append(parts, check(p.Check))
	}
	if p.Description != "" {
		parts = append(parts, strings.Join(strings.Fields(p.Description), " "))
	}
	if len(parts) == 0 {
		if p.User == "world" {
			return "none"
		}
		return "any valid token"
	}
	return strings.Join(parts, ". ")
}

func check(c []any) string {
	kind, _ := c[0].(string)
	switch kind {
	case "and", "or":
		var parts []string
		for _, sub := range c[1:] {
			if s, ok := sub.([]any); ok {
				parts = append(parts, check(s))
			}
		}
		return "(" + strings.Join(parts, " "+kind+" ") + ")"
	case "perm":
		join := " and "
		for i, v := range c {
			if v == "any" && i+1 < len(c) && truthy(c[i+1]) {
				join = " or "
			}
		}
		var privs []string
		if list, ok := c[2].([]any); ok {
			for _, v := range list {
				privs = append(privs, fmt.Sprint(v))
			}
		}
		return strings.Join(privs, join) + " on " + fmt.Sprint(c[1])
	case "userid-group":
		return "User.Modify on the user's group"
	case "userid-param":
		return "the token's own user, or a user it may manage"
	}
	b, _ := json.Marshal(c)
	return string(b)
}

func writeSchema(s api.Schema) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression) // no timestamp, so the output is reproducible
	if _, err := z.Write(raw); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	fmt.Printf("%d calls, %d KiB\n", len(s.Endpoints), buf.Len()>>10)
	return os.WriteFile("internal/api/schema.json.gz", buf.Bytes(), 0o600)
}

func writeDocs(s api.Schema) {
	var b strings.Builder
	reachable := 0
	for _, e := range s.Endpoints {
		if e.Blocked() == "" {
			reachable++
		}
	}
	fmt.Fprintf(&b, "# Every API call\n\n<!-- Generated by `make docs`. Don't edit. -->\n\n")
	fmt.Fprintf(&b, "All %d calls of the Proxmox VE %s API, and the [mode](../configuration.md#modes) each one needs.\n", len(s.Endpoints), s.Version)
	fmt.Fprintf(&b, "%d of them can be called through this server. The others are marked *no*, with the reason.\n\n", reachable)
	b.WriteString("*Confirm* marks calls that can interrupt a service or lose data: they need the `confirm` argument\n")
	b.WriteString("(see [Tools](tools.md#confirming-dangerous-calls)).\n")
	section := ""
	for _, e := range s.Endpoints {
		if sec := e.Section(); sec != section {
			section = sec
			fmt.Fprintf(&b, "\n## %s\n\n| Call | What it does | Mode | Confirm |\n|---|---|---|---|\n", sec)
		}
		mode, confirm := e.Mode().String(), ""
		if why := e.Blocked(); why != "" {
			mode = "*no*: " + why
		} else if e.Dangerous() {
			confirm = "yes"
		}
		first, _, _ := strings.Cut(e.Description, "\n")
		first = strings.NewReplacer("|", "\\|", "<", "&lt;", ">", "&gt;").Replace(first)
		fmt.Fprintf(&b, "| `%s %s` | %s | %s | %s |\n", e.Method, e.Path, first, mode, confirm)
	}
	if err := os.WriteFile("docs/reference/api-calls.md", []byte(b.String()), 0o600); err != nil {
		log.Fatal(err)
	}
}
