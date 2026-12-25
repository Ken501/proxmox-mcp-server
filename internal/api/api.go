// Package api is a catalog of every call in the Proxmox VE API, built from the
// definition Proxmox publishes. It finds calls, checks their parameters and decides
// which mode of the server may make them.
package api

import (
	"bytes"
	"cmp"
	"compress/gzip"
	_ "embed" // the schema
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed schema.json.gz
var compressed []byte

// Schema is the content of schema.json.gz.
type Schema struct {
	// Version of Proxmox VE the schema describes.
	Version   string     `json:"version"`
	Endpoints []Endpoint `json:"endpoints"`
}

// Endpoint is one API call.
type Endpoint struct {
	Method      string           `json:"method"`
	Path        string           `json:"path"` // with placeholders: /nodes/{node}/qemu/{vmid}
	Description string           `json:"description"`
	Params      map[string]Param `json:"params"`
	Permissions string           `json:"permissions"`
	NoToken     bool             `json:"no_token,omitempty"`
}

// Param is a parameter of a call. A name such as net[n] stands for net0, net1, ...
type Param struct {
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Enum        []any    `json:"enum,omitempty"`
	Default     any      `json:"default,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty"`
	Format      string   `json:"format,omitempty"`
	URLEncoded  bool     `json:"urlEncoded,omitempty"` // Proxmox wants the value itself URL-encoded
	Sensitive   bool     `json:"sensitive,omitempty"`
}

// Catalog finds calls.
type Catalog struct{ schema Schema }

// Load reads the embedded schema.
func Load() (*Catalog, error) {
	z, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("open the API schema: %w", err)
	}
	c := &Catalog{}
	if err := json.NewDecoder(z).Decode(&c.schema); err != nil {
		return nil, fmt.Errorf("read the API schema: %w", err)
	}
	return c, nil
}

// Schema returns the whole schema.
func (c *Catalog) Schema() Schema { return c.schema }

// Mode decides what the server may do. Each mode includes the ones before it.
type Mode int

const (
	// ReadOnly allows only calls that read.
	ReadOnly Mode = iota
	// Operate adds power actions, new snapshots and new backups.
	Operate
	// Manage adds creating, changing, moving and deleting guests, their storage content,
	// pools, and backup, replication and high-availability jobs.
	Manage
	// Admin adds everything else: users and permissions, nodes, networks, disks,
	// storages, firewalls, SDN, Ceph, the cluster, and commands inside guests.
	Admin
)

var modeNames = []string{"read-only", "operate", "manage", "admin"}

func (m Mode) String() string { return modeNames[m] }

// ParseMode returns the mode called name.
func ParseMode(name string) (Mode, error) {
	if i := slices.Index(modeNames, name); i >= 0 {
		return Mode(i), nil
	}
	return ReadOnly, fmt.Errorf("unknown mode %q: use %s", name, strings.Join(modeNames, ", "))
}

var (
	// Reading these exposes more than state: files and command output of a guest.
	adminReads = regexp.MustCompile(`/(agent/(file-read|exec-status)|file-restore/download)$`)
	// These make Proxmox fetch an address the caller chooses.
	manageReads = regexp.MustCompile(`/query-(url-metadata|oci-repo-tags)$`)

	operateCalls = regexp.MustCompile(`^POST (` +
		`/nodes/\{node\}/(qemu|lxc)/\{vmid\}/(status/[a-z]+|snapshot|agent/(ping|fsfreeze-status|fstrim|shutdown|suspend-[a-z]+))` +
		`|/nodes/\{node\}/(vzdump|startall|stopall|suspendall|wakeonlan)` +
		`|/nodes/\{node\}/replication/\{id\}/schedule_now` +
		`|/cluster/bulk-action/guest/(start|shutdown|suspend)` +
		`)$`)

	// Within the areas of manage, these reach into a guest or past the cluster.
	adminGuestCalls = regexp.MustCompile(`/(agent(/.*)?|monitor|remote_migrate|mtunnel|dbus-vmstate|vncproxy|termproxy|spiceproxy|firewall/.*)$`)

	manageCalls = regexp.MustCompile(`^[A-Z]+ (` +
		`/nodes/\{node\}/(qemu|lxc|migrateall)(/.*)?` +
		`|/nodes/\{node\}/storage/\{storage\}/.*` +
		`|/nodes/\{node\}/aplinfo` +
		`|/nodes/\{node\}/tasks/\{upid\}` +
		`|/pools(/.*)?` +
		`|/cluster/(backup|replication|ha|bulk-action)(/.*)?` +
		`)$`)

	// Besides every DELETE, these can interrupt a service or lose data.
	dangerousCalls = regexp.MustCompile(`^(POST|PUT) (` +
		`.*/status/(stop|reset)` +
		`|.*/snapshot/\{snapname\}/rollback` +
		`|.*/(stopall|unlink|remote_migrate|monitor|agent/exec|agent/file-write|agent/set-user-password)` +
		`|/nodes/\{node\}/(status|execute|network|disks/.*|ceph/(osd|stop|restart|restart-bulk|init))` +
		`|/cluster/(sdn/rollback|ceph/restart-bulk|config.*|ha/status/disarm-ha)` +
		`)$`)
)

func (e Endpoint) String() string { return e.Method + " " + e.Path }

// Mode returns the lowest mode that may make the call. A call no rule knows, such as
// one a newer Proxmox adds, needs Admin.
func (e Endpoint) Mode() Mode {
	call := e.String()
	switch {
	case e.Method == "GET" && adminReads.MatchString(e.Path):
		return Admin
	case e.Method == "GET" && manageReads.MatchString(e.Path):
		return Manage
	case e.Method == "GET":
		return ReadOnly
	case operateCalls.MatchString(call):
		return Operate
	case manageCalls.MatchString(call) && !adminGuestCalls.MatchString(e.Path):
		return Manage
	}
	return Admin
}

// Dangerous reports whether the call can interrupt a service or lose data.
func (e Endpoint) Dangerous() bool {
	return e.Method == "DELETE" || dangerousCalls.MatchString(e.String())
}

// DangerousWith reports whether the call is dangerous with these parameters: force
// overwrites guests and destroys disks, and delete removes the source of a moved disk.
func (e Endpoint) DangerousWith(params url.Values) bool {
	return e.Dangerous() || (e.Method != "GET" && (params.Get("force") == "1" ||
		(strings.Contains(e.Path, "/move_") && params.Get("delete") == "1")))
}

// Group is the area of the API a call belongs to: access, cluster, lxc, node, pools,
// qemu, storage or version.
func (e Endpoint) Group() string {
	parts := strings.Split(strings.Trim(e.Path, "/"), "/")
	if parts[0] != "nodes" {
		return parts[0]
	}
	if len(parts) > 2 && slices.Contains([]string{"qemu", "lxc", "storage"}, parts[2]) {
		return parts[2]
	}
	return "node"
}

// Blocked returns why the server can't make the call, or "".
func (e Endpoint) Blocked() string {
	switch {
	case strings.HasSuffix(e.Path, "websocket"):
		return "a console stream, not a request"
	case e.NoToken:
		return "Proxmox refuses API tokens"
	}
	return ""
}

// Section groups calls in the docs.
func (e Endpoint) Section() string {
	parts := strings.Split(strings.Trim(e.Path, "/"), "/")
	switch {
	case parts[0] == "nodes" && len(parts) > 2:
		return "Node: " + parts[2]
	case parts[0] == "cluster" && len(parts) > 1:
		return "Cluster: " + parts[1]
	}
	return parts[0]
}

// ToolName returns a unique name for the call as an MCP tool.
func (e Endpoint) ToolName() string {
	path := strings.TrimPrefix(e.Path, "/nodes/{node}/")
	if path != e.Path {
		path = "/node/" + path
	}
	return strings.ToLower(e.Method) + strings.TrimRight(nonWord.ReplaceAllString(path, "_"), "_")
}

var nonWord = regexp.MustCompile(`[^A-Za-z0-9]+`)

// Match finds a call by method and path. The path's variable parts may be placeholders
// ({vmid}) or values; values are returned.
func (c *Catalog) Match(method, path string) (Endpoint, map[string]string, error) {
	method = strings.ToUpper(strings.TrimSpace(method))
	path = "/" + strings.Trim(strings.TrimPrefix(strings.TrimSpace(path), "/api2/json"), "/")
	want := strings.Split(path, "/")
	var best *Endpoint
	var bestVars map[string]string
	bestFixed, others := -1, []string{}
	for i := range c.schema.Endpoints {
		e := &c.schema.Endpoints[i]
		vars, fixed, ok := matchPath(strings.Split(e.Path, "/"), want)
		if !ok {
			continue
		}
		if e.Method != method {
			others = append(others, e.String())
			continue
		}
		if fixed > bestFixed {
			best, bestVars, bestFixed = e, vars, fixed
		}
	}
	if best == nil {
		if len(others) > 0 {
			return Endpoint{}, nil, fmt.Errorf("there is no %s %s, but there is %s", method, path, strings.Join(others, ", "))
		}
		return Endpoint{}, nil, fmt.Errorf("the Proxmox API has no path %s; search with find_api_calls. Write a slash inside a value as %%2F, or use a placeholder such as {volume} and pass the value in params", path)
	}
	return *best, bestVars, nil
}

func matchPath(pattern, want []string) (map[string]string, int, bool) {
	if len(pattern) != len(want) {
		return nil, 0, false
	}
	vars, fixed := map[string]string{}, 0
	for i, p := range pattern {
		switch {
		case p == want[i]:
			fixed++
		case !strings.HasPrefix(p, "{") || want[i] == "":
			return nil, 0, false
		default:
			v, err := url.PathUnescape(want[i])
			if err != nil {
				return nil, 0, false
			}
			vars[strings.Trim(p, "{}")] = v
		}
	}
	return vars, fixed, true
}

// Find returns the calls that match every word of query, best first.
func (c *Catalog) Find(query, method string, mode Mode) []Endpoint {
	words := strings.Fields(strings.ToLower(query))
	type hit struct {
		e     Endpoint
		score int
	}
	var hits []hit
	for _, e := range c.schema.Endpoints {
		if (method != "" && !strings.EqualFold(method, e.Method)) || e.Mode() > mode || e.Blocked() != "" {
			continue
		}
		path, desc := strings.ToLower(e.Path), strings.ToLower(e.Description)
		score, all := 0, true
		for _, w := range words {
			switch {
			case slices.Contains(strings.Split(path, "/"), w):
				score += 4
			case strings.Contains(path, w):
				score += 3
			case strings.Contains(desc, w):
				score += 2
			case e.hasParam(w):
				score++
			case strings.EqualFold(e.Method, w):
				score++
			default:
				all = false
			}
		}
		if all {
			hits = append(hits, hit{e, score})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		return cmp.Or(b.score-a.score, len(a.e.Path)-len(b.e.Path))
	})
	out := make([]Endpoint, len(hits))
	for i, h := range hits {
		out[i] = h.e
	}
	return out
}

func (e Endpoint) hasParam(word string) bool {
	for name := range e.Params {
		if strings.Contains(strings.ToLower(name), word) {
			return true
		}
	}
	return false
}

// Request is a checked call, ready to send.
type Request struct {
	Path   string // escaped
	Values url.Values
	// Vars are the values of the path's placeholders.
	Vars map[string]string
}

// Build checks params against the call's definition and fills in its path.
func (e Endpoint) Build(vars map[string]string, params map[string]any) (Request, error) {
	r := Request{Values: url.Values{}, Vars: map[string]string{}}
	for k, v := range vars {
		if strings.HasPrefix(v, "{") {
			continue // a placeholder; its value is in params
		}
		r.Vars[k] = v
	}
	var problems []string
	for name, value := range params {
		p, ok := e.param(name)
		inPath := strings.Contains(e.Path, "{"+name+"}")
		if !ok && !inPath {
			problems = append(problems, fmt.Sprintf("unknown parameter %q", name))
			continue
		}
		values, err := p.encode(value)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		if p.URLEncoded && !inPath {
			// Values that are encoded already have no spaces; leave them alone.
			for i, v := range values {
				if strings.ContainsAny(v, " \n") {
					values[i] = strings.ReplaceAll(url.QueryEscape(strings.TrimSpace(v)), "+", "%20")
				}
			}
		}
		if inPath {
			if old, ok := r.Vars[name]; ok && len(values) == 1 && old != values[0] {
				problems = append(problems, fmt.Sprintf("%s is %q in the path but %q in params", name, old, values[0]))
			}
			if len(values) == 1 {
				r.Vars[name] = values[0]
			}
			continue
		}
		r.Values[name] = values
	}
	for name, p := range e.Params {
		if p.Required && !r.Values.Has(name) && !strings.Contains(e.Path, "{"+name+"}") && !strings.Contains(name, "[n]") {
			problems = append(problems, fmt.Sprintf("missing required parameter %q", name))
		}
	}
	segments := strings.Split(e.Path, "/")
	for i, s := range segments {
		if !strings.HasPrefix(s, "{") {
			continue
		}
		name := strings.Trim(s, "{}")
		v := r.Vars[name]
		switch {
		case v == "":
			problems = append(problems, fmt.Sprintf("missing required parameter %q", name))
		case v == "." || v == ".." || strings.ContainsFunc(v, func(c rune) bool { return c < ' ' }):
			problems = append(problems, fmt.Sprintf("%s: %q is not valid", name, v))
		}
		segments[i] = url.PathEscape(v)
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		return Request{}, fmt.Errorf("%s: %s", e, strings.Join(problems, "; "))
	}
	r.Path = strings.Join(segments, "/")
	return r, nil
}

var indexed = regexp.MustCompile(`^(.*?)\d+$`)

// param finds a parameter's definition; net0 is defined by net[n].
func (e Endpoint) param(name string) (Param, bool) {
	if p, ok := e.Params[name]; ok {
		return p, !strings.Contains(name, "[n]")
	}
	if m := indexed.FindStringSubmatch(name); m != nil {
		p, ok := e.Params[m[1]+"[n]"]
		return p, ok
	}
	return Param{}, false
}

// IsSensitive reports whether a parameter's value must not be logged.
func (e Endpoint) IsSensitive(name string) bool {
	p, ok := e.param(name)
	return ok && p.Sensitive || SecretName(name)
}

// encode checks a value and turns it into form values.
func (p Param) encode(value any) ([]string, error) {
	if list, ok := value.([]any); ok {
		out := make([]string, 0, len(list))
		for _, v := range list {
			s, err := scalar(v)
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		if p.Type != "array" {
			return []string{strings.Join(out, ",")}, nil // the API's own list format
		}
		return out, nil
	}
	s, err := scalar(value)
	if err != nil {
		return nil, err
	}
	switch p.Type {
	case "boolean":
		switch strings.ToLower(s) {
		case "1", "true", "yes", "on":
			s = "1"
		case "0", "false", "no", "off":
			s = "0"
		default:
			return nil, fmt.Errorf("%q is not true or false", s)
		}
	case "integer", "number":
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || (p.Type == "integer" && f != math.Trunc(f)) {
			return nil, fmt.Errorf("%q is not an %s", s, p.Type)
		}
		if p.Minimum != nil && f < *p.Minimum {
			return nil, fmt.Errorf("%s is below the minimum of %v", s, *p.Minimum)
		}
		if p.Maximum != nil && f > *p.Maximum {
			return nil, fmt.Errorf("%s is above the maximum of %v", s, *p.Maximum)
		}
	}
	if len(p.Enum) > 0 && !slices.ContainsFunc(p.Enum, func(v any) bool { return fmt.Sprint(v) == s }) {
		return nil, fmt.Errorf("%q is not one of %v", s, p.Enum)
	}
	return []string{s}, nil
}

func scalar(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case bool:
		if v {
			return "1", nil
		}
		return "0", nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	}
	return "", fmt.Errorf("must be a string, number, boolean or list of them; write structured values in the API's key=value,key=value form")
}

var secretName = regexp.MustCompile(`(?i)(password|passwd|secret|private.?key|^key$|token$|^ticket$|^cipassword$)`)

// SecretName reports whether a field's name says that it holds a secret.
func SecretName(name string) bool { return secretName.MatchString(name) }

// InputSchema returns the JSON schema of the call's parameters.
func (e Endpoint) InputSchema() map[string]any {
	properties, patterns, required := map[string]any{}, map[string]any{}, []string{}
	for name, p := range e.Params {
		s := map[string]any{"type": p.Type}
		if p.Type == "array" {
			s["items"] = map[string]any{}
		}
		desc := p.Description
		if p.Format != "" {
			desc = strings.TrimSpace(desc + " Format: " + p.Format)
		}
		if desc != "" {
			s["description"] = desc
		}
		if len(p.Enum) > 0 {
			s["enum"] = p.Enum
		}
		if p.Minimum != nil {
			s["minimum"] = *p.Minimum
		}
		if p.Maximum != nil {
			s["maximum"] = *p.Maximum
		}
		if base, ok := strings.CutSuffix(name, "[n]"); ok {
			patterns["^"+regexp.QuoteMeta(base)+"[0-9]+$"] = s
			continue
		}
		properties[name] = s
		if p.Required || strings.Contains(e.Path, "{"+name+"}") {
			required = append(required, name)
		}
	}
	slices.Sort(required)
	out := map[string]any{"type": "object", "properties": properties, "required": required}
	if len(patterns) > 0 {
		out["patternProperties"] = patterns
	}
	return out
}
