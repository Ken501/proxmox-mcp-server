package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ken501/proxmox-mcp-server/internal/api"
	"github.com/Ken501/proxmox-mcp-server/internal/proxmox"
)

// maxResult is the largest result, in bytes, sent back to the model.
const maxResult = 100_000

func (t *tools) addAPI() {
	add(t, api.ReadOnly, reads, "find_api_calls", "Find API calls",
		"Searches every call of the Proxmox VE API by words from its path, description or parameters, for example \"firewall rules\" or \"zfs\". Lists only calls this server's mode allows.", t.findCalls)
	add(t, api.ReadOnly, reads, "describe_api_call", "Describe an API call",
		"Shows an API call's parameters, the permissions it needs and whether it needs confirm. Read this before api_write or api_delete.", t.describeCall)
	add(t, api.ReadOnly, reads, "api_read", "Read from the API",
		"Makes any GET call of the Proxmox VE API. For long lists, use fields and limit to keep the result small.", t.apiRead)
	add(t, api.Operate, disrupts, "api_write", "Change through the API",
		"Makes any POST or PUT call of the Proxmox VE API that this server's mode allows. Check the parameters with describe_api_call first.", t.apiWrite)
	add(t, api.Manage, disrupts, "api_delete", "Delete through the API",
		"Makes any DELETE call of the Proxmox VE API that this server's mode allows. Always needs confirm. Ask the user first.", t.apiDelete)
	if t.UploadDir != "" {
		add(t, api.Manage, changes, "upload_file", "Upload a file",
			"Uploads an ISO image, container template or disk image from the server's upload directory to a storage. To fetch a file from the web instead, use POST /nodes/{node}/storage/{storage}/download-url.", t.uploadFile)
	}
}

type findArgs struct {
	Query  string `json:"query" jsonschema:"words to look for; all of them must match"`
	Method string `json:"method,omitempty" jsonschema:"only GET, POST, PUT or DELETE calls"`
	Limit  int    `json:"limit,omitempty" jsonschema:"most calls to return, 25 by default, 200 at most"`
}

type callSummary struct {
	Call        string `json:"call"`
	Description string `json:"description"`
}

func (t *tools) findCalls(_ context.Context, in findArgs) (any, error) {
	hits := t.Catalog.Find(in.Query, in.Method, t.Mode)
	out := []callSummary{}
	for _, e := range hits[:min(len(hits), orDefault(in.Limit, 25, 200))] {
		first, _, _ := strings.Cut(e.Description, "\n")
		out = append(out, callSummary{e.String(), first})
	}
	result := map[string]any{"found": len(hits), "calls": out}
	if len(hits) == 0 {
		if n := len(t.Catalog.Find(in.Query, in.Method, api.Admin)); n > 0 {
			result["note"] = fmt.Sprintf("%d calls match, but they need a higher mode than %s", n, t.Mode)
		}
	}
	return result, nil
}

type describeArgs struct {
	Method string `json:"method" jsonschema:"GET, POST, PUT or DELETE"`
	Path   string `json:"path" jsonschema:"path of the call, for example /nodes/{node}/qemu/{vmid}/config"`
}

func (t *tools) describeCall(_ context.Context, in describeArgs) (any, error) {
	e, _, err := t.Catalog.Match(in.Method, in.Path)
	if err != nil {
		return nil, err
	}
	out := struct {
		Call        string         `json:"call"`
		Description string         `json:"description"`
		Permissions string         `json:"permissions"`
		Mode        string         `json:"needs_mode"`
		Confirm     string         `json:"confirm,omitempty"`
		Unavailable string         `json:"unavailable,omitempty"`
		Schema      string         `json:"schema_version"`
		Parameters  map[string]any `json:"parameters"`
	}{Call: e.String(), Description: e.Description, Permissions: e.Permissions, Mode: e.Mode().String(),
		Schema: "Proxmox VE " + t.Catalog.Schema().Version, Parameters: e.InputSchema()}
	if e.Dangerous() {
		out.Confirm = "required: " + confirmHelp(e)
	}
	if why := e.Blocked(); why != "" {
		out.Unavailable = why
	} else if e.Mode() > t.Mode {
		out.Unavailable = fmt.Sprintf("this server runs in %s mode", t.Mode)
	}
	return out, nil
}

type apiReadArgs struct {
	Path   string         `json:"path" jsonschema:"path of the call, with values (/nodes/pve1/qemu/100/config) or placeholders filled from params"`
	Params map[string]any `json:"params,omitempty" jsonschema:"the call's parameters"`
	Fields []string       `json:"fields,omitempty" jsonschema:"keep only these fields of each entry"`
	Limit  int            `json:"limit,omitempty" jsonschema:"for lists, most entries to return, 200 by default"`
	Offset int            `json:"offset,omitempty" jsonschema:"for lists, entries to skip"`
}

func (t *tools) apiRead(ctx context.Context, in apiReadArgs) (any, error) {
	e, vars, err := t.Catalog.Match("GET", in.Path)
	if err != nil {
		return nil, err
	}
	return t.read(ctx, e, vars, in)
}

func (t *tools) read(ctx context.Context, e api.Endpoint, vars map[string]string, in apiReadArgs) (any, error) {
	req, err := t.prepare(e, vars, in.Params)
	if err != nil {
		return nil, err
	}
	var data any
	if err := t.pve.Get(ctx, req.Path, req.Values, &data); err != nil {
		return nil, err
	}
	data = redact(data)
	out := map[string]any{}
	if list, ok := data.([]any); ok {
		out["total"] = len(list)
		start := min(max(in.Offset, 0), len(list))
		list = list[start:min(len(list), start+orDefault(in.Limit, 200, 10_000))]
		for i := range list {
			list[i] = keep(list[i], in.Fields)
		}
		out["returned"], data = len(list), list
	} else {
		if object, ok := data.(map[string]any); ok {
			if err := checkObject(object, in.Fields); err != nil {
				return nil, err
			}
		}
		data = keep(data, in.Fields)
	}
	out["data"] = data
	return bounded(out)
}

// checkObject returns an error that names an object's fields when it has none of the wanted
// ones, or is too large to return.
func checkObject(object map[string]any, fields []string) error {
	kept, _ := keep(object, fields).(map[string]any)
	if len(fields) > 0 && len(kept) == 0 && len(object) > 0 {
		return fmt.Errorf("the result has none of these fields; it has: %s", strings.Join(slices.Sorted(maps.Keys(object)), ", "))
	}
	raw, err := json.Marshal(kept)
	if err != nil || len(raw) <= maxResult {
		return err
	}
	var sizes []string
	for _, k := range slices.Sorted(maps.Keys(kept)) {
		b, _ := json.Marshal(kept[k])
		sizes = append(sizes, fmt.Sprintf("%s (%.1f KB)", k, float64(len(b))/1000))
	}
	return fmt.Errorf("the result is %d KB, more than the limit of %d KB: choose from its fields with fields: %s", len(raw)/1000, maxResult/1000, strings.Join(sizes, ", "))
}

// keep returns only the given fields of an object.
func keep(v any, fields []string) any {
	object, ok := v.(map[string]any)
	if !ok || len(fields) == 0 {
		return v
	}
	out := map[string]any{}
	for _, f := range fields {
		if x, ok := object[f]; ok {
			out[f] = x
		}
	}
	return out
}

func bounded(out any) (any, error) {
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxResult {
		return nil, fmt.Errorf("the result is %d KB, more than the limit of %d KB: ask for fewer entries with limit, for fewer fields with fields, or use the call's own filters", len(raw)/1000, maxResult/1000)
	}
	return out, nil
}

type apiWriteArgs struct {
	Method  string         `json:"method" jsonschema:"POST or PUT"`
	Path    string         `json:"path" jsonschema:"path of the call, with values (/nodes/pve1/qemu/100/config) or placeholders filled from params"`
	Params  map[string]any `json:"params,omitempty" jsonschema:"the call's parameters"`
	Confirm string         `json:"confirm,omitempty" jsonschema:"for calls that need it: the guest's exact name, or else the last value in the path"`
	Wait    *int           `json:"wait_seconds,omitempty" jsonschema:"how long to wait for the task the call starts, 30 by default, 300 at most, 0 to not wait"`
}

func (t *tools) apiWrite(ctx context.Context, in apiWriteArgs) (any, error) {
	method := strings.ToUpper(in.Method)
	if method != "POST" && method != "PUT" {
		return nil, errors.New("method must be POST or PUT; use api_read to read and api_delete to delete")
	}
	e, vars, err := t.Catalog.Match(method, in.Path)
	if err != nil {
		return nil, err
	}
	return t.change(ctx, e, vars, in.Params, in.Confirm, in.Wait)
}

type apiDeleteArgs struct {
	Path    string         `json:"path" jsonschema:"path of the call, with values (/pools/test) or placeholders filled from params"`
	Params  map[string]any `json:"params,omitempty" jsonschema:"the call's parameters"`
	Confirm string         `json:"confirm" jsonschema:"for guests, the guest's exact name; otherwise the last value in the path"`
	Wait    *int           `json:"wait_seconds,omitempty" jsonschema:"how long to wait for the task the call starts, 30 by default, 300 at most, 0 to not wait"`
}

func (t *tools) apiDelete(ctx context.Context, in apiDeleteArgs) (any, error) {
	e, vars, err := t.Catalog.Match("DELETE", in.Path)
	if err != nil {
		return nil, err
	}
	return t.change(ctx, e, vars, in.Params, in.Confirm, in.Wait)
}

// prepare checks a call against the server's mode and the call's definition.
func (t *tools) prepare(e api.Endpoint, vars map[string]string, params map[string]any) (api.Request, error) {
	if why := e.Blocked(); why != "" {
		return api.Request{}, fmt.Errorf("%s can't be called: %s", e, why)
	}
	if e.Mode() > t.Mode {
		return api.Request{}, fmt.Errorf("%s needs %s mode; this server runs in %s mode", e, e.Mode(), t.Mode)
	}
	return e.Build(vars, params)
}

// change makes a call that isn't a read, and waits for the task it starts.
func (t *tools) change(ctx context.Context, e api.Endpoint, vars map[string]string, params map[string]any, confirm string, wait *int) (any, error) {
	req, err := t.prepare(e, vars, params)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(e.Path, "/upload") {
		return nil, errors.New("use the upload_file tool to upload a file, or the storage's download-url call to fetch one from the web")
	}
	if e.DangerousWith(req.Values) {
		if err := t.confirm(ctx, e, req, confirm); err != nil {
			return nil, err
		}
	}
	shown := map[string]any{}
	for k, v := range req.Values {
		shown[k] = strings.Join(v, ",")
		if e.IsSensitive(k) {
			shown[k] = "[redacted]"
		}
	}
	t.logChange(e.Method, req.Path, shown)
	var data any
	if err := t.pve.Do(ctx, e.Method, req.Path, req.Values, &data); err != nil {
		return nil, err
	}
	if s, ok := data.(string); ok && proxmox.IsTask(s) {
		return t.wait(ctx, s, wait)
	}
	return bounded(map[string]any{"done": true, "data": data})
}

func confirmHelp(e api.Endpoint) string {
	if strings.Contains(e.Path, "{vmid}") {
		return "the guest's exact name"
	}
	parts := strings.Split(e.Path, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.HasPrefix(parts[i], "{") {
			return "the value of " + strings.Trim(parts[i], "{}")
		}
	}
	return fmt.Sprintf("the word %q", parts[len(parts)-1])
}

// confirm makes the caller name what it is about to disrupt, so a wrong ID stops here.
func (t *tools) confirm(ctx context.Context, e api.Endpoint, req api.Request, got string) error {
	parts := strings.Split(e.Path, "/")
	want := parts[len(parts)-1]
	if id := cmp.Or(req.Vars["vmid"], req.Values.Get("vmid")); id != "" && (strings.Contains(e.Path, "/qemu") || strings.Contains(e.Path, "/lxc")) {
		vmid, err := strconv.Atoi(id)
		if err != nil {
			return fmt.Errorf("vmid %q is not a number", id)
		}
		r, err := t.pve.Guest(ctx, vmid)
		if err != nil {
			return err
		}
		return confirmGuest(r, got)
	}
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.HasPrefix(parts[i], "{") {
			want = req.Vars[strings.Trim(parts[i], "{}")]
			break
		}
	}
	if got != want {
		return fmt.Errorf("%s can interrupt a service or lose data. Ask the user, then set confirm to %s", e, confirmHelp(e))
	}
	return nil
}

func confirmGuest(r proxmox.Resource, got string) error {
	if got == "" || got != r.Name {
		return fmt.Errorf("this can interrupt or destroy guest %d. Check that it is the right one with get_guest, ask the user, then confirm with the guest's exact name", int(r.VMID))
	}
	return nil
}

type taskResult struct {
	Task   string `json:"task"`
	State  string `json:"state"` // running, succeeded or failed
	Result string `json:"result,omitempty"`
	Note   string `json:"note,omitempty"`
}

func newTaskResult(upid string, ts proxmox.TaskStatus) taskResult {
	r := taskResult{Task: upid, State: "succeeded", Result: ts.ExitStatus}
	switch {
	case !ts.Done():
		r.State = "running"
	case ts.Failed():
		r.State = "failed"
	}
	return r
}

// wait follows a task the server just started.
func (t *tools) wait(ctx context.Context, upid string, seconds *int) (any, error) {
	limit := 30
	if seconds != nil {
		limit = min(max(*seconds, 0), 300)
	}
	ts, err := t.pve.WaitTask(ctx, upid, time.Duration(limit)*time.Second)
	if err != nil {
		// The change was accepted; an error here must not look like it wasn't.
		return taskResult{Task: upid, State: "unknown", Note: "Proxmox accepted the task, but its status can't be read: " + err.Error()}, nil
	}
	r := newTaskResult(upid, ts)
	switch r.State {
	case "running":
		r.Note = "Proxmox is still working on it. Follow it with get_task."
	case "failed":
		log, _ := t.pve.TaskLog(ctx, upid, 15)
		return nil, fmt.Errorf("the task failed: %s\ntask: %s\nlog:\n%s", ts.ExitStatus, upid, strings.Join(log, "\n"))
	}
	return r, nil
}

type uploadArgs struct {
	Node    string `json:"node" jsonschema:"node to upload through"`
	Storage string `json:"storage" jsonschema:"storage to upload to"`
	Content string `json:"content" jsonschema:"iso, vztmpl or import"`
	File    string `json:"file" jsonschema:"name of the file, relative to the server's upload directory"`
	Wait    *int   `json:"wait_seconds,omitempty" jsonschema:"how long to wait for the import task, 30 by default, 300 at most"`
}

func (t *tools) uploadFile(ctx context.Context, in uploadArgs) (any, error) {
	if err := errors.Join(checkName("node", in.Node), checkName("storage", in.Storage)); err != nil {
		return nil, err
	}
	if !filepath.IsLocal(in.File) {
		return nil, errors.New("file must be a relative path inside the upload directory")
	}
	root, err := filepath.EvalSymlinks(t.UploadDir)
	if err != nil {
		return nil, fmt.Errorf("open the upload directory: %w", err)
	}
	file, err := filepath.EvalSymlinks(filepath.Join(root, in.File))
	if err != nil {
		return nil, fmt.Errorf("no file %q in the upload directory", in.File)
	}
	if rel, err := filepath.Rel(root, file); err != nil || !filepath.IsLocal(rel) {
		return nil, errors.New("file links to a place outside the upload directory")
	}
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a file", in.File)
	}
	path := "/nodes/" + in.Node + "/storage/" + in.Storage + "/upload"
	t.logChange("POST", path, map[string]any{"content": in.Content, "file": in.File})
	var upid string
	if err := t.pve.Upload(ctx, path, url.Values{"content": {in.Content}}, file, &upid); err != nil {
		return nil, err
	}
	return t.wait(ctx, upid, in.Wait)
}

// addAPITools registers one tool per API call of the chosen groups.
func (t *tools) addAPITools() error {
	if len(t.APITools) == 0 {
		return nil
	}
	var groups []string
	for _, e := range t.Catalog.Schema().Endpoints {
		if g := e.Group(); !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
	}
	for _, g := range t.APITools {
		if g != "all" && !slices.Contains(groups, g) {
			return fmt.Errorf("unknown API group %q: use all, or any of %s", g, strings.Join(groups, ", "))
		}
	}
	for _, e := range t.Catalog.Schema().Endpoints {
		if e.Mode() > t.Mode || e.Blocked() != "" || strings.HasSuffix(e.Path, "/upload") ||
			(!slices.Contains(t.APITools, "all") && !slices.Contains(t.APITools, e.Group())) {
			continue
		}
		t.addAPITool(e)
	}
	return nil
}

func (t *tools) addAPITool(e api.Endpoint) {
	schema := e.InputSchema()
	properties := schema["properties"].(map[string]any)
	kind := reads
	if e.Method != "GET" {
		kind = changes
		properties["wait_seconds"] = map[string]any{"type": "integer", "description": "how long to wait for the task the call starts, 30 by default, 300 at most, 0 to not wait"}
		properties["confirm"] = map[string]any{"type": "string", "description": "for calls that can interrupt a service or lose data: " + confirmHelp(e)}
		if e.Dangerous() {
			kind = disrupts
			schema["required"] = append(schema["required"].([]string), "confirm")
		}
	}
	name := e.ToolName()
	t.mcp.AddTool(&mcp.Tool{
		Name: name, Description: e.Description + "\n\nProxmox API: " + e.String(), InputSchema: schema, Annotations: annotations(e.String(), kind),
	}, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		out, err := t.callAPITool(ctx, e, r.Params.Arguments)
		t.logCall(name, start, err)
		var res mcp.CallToolResult
		if err != nil {
			res.SetError(err)
			return &res, nil
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return nil, err
		}
		res.Content, res.StructuredContent = []mcp.Content{&mcp.TextContent{Text: string(raw)}}, json.RawMessage(raw)
		return &res, nil
	})
}

func (t *tools) callAPITool(ctx context.Context, e api.Endpoint, raw json.RawMessage) (any, error) {
	params := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, fmt.Errorf("read the arguments: %w", err)
		}
	}
	if e.Method == "GET" {
		return t.read(ctx, e, nil, apiReadArgs{Params: params})
	}
	confirm, _ := params["confirm"].(string)
	var wait *int
	if f, ok := params["wait_seconds"].(float64); ok {
		n := int(f)
		wait = &n
	}
	delete(params, "confirm")
	delete(params, "wait_seconds")
	return t.change(ctx, e, nil, params, confirm, wait)
}
