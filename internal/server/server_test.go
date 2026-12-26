package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ken501/proxmox-mcp-server/internal/api"
	"github.com/Ken501/proxmox-mcp-server/internal/proxmox"
)

const (
	upid     = "UPID:pve1:000A1B2C:0123ABCD:6702F1C0:qmstart:100:mcp@pve!test:"
	failedID = "UPID:pve1:000A1B2C:0123ABCD:6702F1C1:qmsnapshot:100:mcp@pve!test:"
)

// fake is a Proxmox API that answers with fixed data and records changes.
type fake struct {
	mu      sync.Mutex
	changes []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "PVEAPIToken=mcp@pve!test=secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/api2/json")
	if r.Method != http.MethodGet {
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			_ = r.ParseMultipartForm(1 << 20)
			file, header, err := r.FormFile("filename")
			if err != nil || r.ContentLength <= 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			body, _ := io.ReadAll(file)
			r.Form.Set("file", header.Filename+":"+string(body))
		}
		_ = r.ParseForm()
		f.mu.Lock()
		f.changes = append(f.changes, r.Method+" "+path+" "+r.Form.Encode())
		f.mu.Unlock()
		answer := any(upid)
		if strings.HasSuffix(path, "/snapshot") {
			answer = failedID
		}
		if strings.HasSuffix(path, "/config") || strings.HasPrefix(path, "/pools") {
			answer = nil
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": answer})
		return
	}
	answers := map[string]string{
		"/cluster/resources?type=node": `[{"type":"node","node":"pve1","status":"online"}]`,
		"/nodes/pve1/status":           `{"small":1,"large":"` + strings.Repeat("x", maxResult) + `"}`,
		"/cluster/ceph/status": `{"health":{"status":"HEALTH_WARN","checks":{"SLOW_OPS":{"severity":"HEALTH_WARN","summary":{"message":"slow ops"},"detail":[{"message":" osd.1 is slow"}]}}},
			"pgmap":{"bytes_used":1073741824,"bytes_total":4294967296,"pgs_by_state":[{"state_name":"active+clean","count":33}]}}`,
		"/nodes/pve1/ceph/osd": `{"root":{"children":[{"type":"root","children":[{"type":"host","children":[{"type":"osd","name":"osd.0","host":"pve1","status":"up","in":1,"commit_latency_ms":3}]},
			{"type":"host","children":[{"type":"osd","name":"osd.1","host":"pve2","status":"up","in":1,"commit_latency_ms":3366}]}]}]}}`,
		"/version":                           `{"version":"9.3.1"}`,
		"/cluster/status":                    `[{"type":"cluster","name":"lab","quorate":1},{"type":"node","name":"pve1","online":1,"ip":"192.0.2.1"}]`,
		"/cluster/backup":                    `[{"id":"nightly","schedule":"02:00"}]`,
		"/cluster/backup-info/not-backed-up": `[{"vmid":101,"name":"dns","type":"lxc"}]`,
		"/cluster/nextid":                    `"105"`,
		"/cluster/tasks":                     `[{"upid":"` + upid + `","node":"pve1","type":"qmstart","id":"100","user":"a@pve","starttime":10,"endtime":"11","status":"OK"},{"upid":"` + failedID + `","node":"pve1","type":"vzdump","id":"100","user":"a@pve","starttime":20,"endtime":21,"status":"no space"}]`,
		"/cluster/resources?type=vm": `[{"type":"qemu","vmid":100,"name":"web","node":"pve1","status":"running","tags":"prod;web","maxmem":2147483648,"mem":1073741824,"cpu":0.25,"maxcpu":2},
			{"type":"lxc","vmid":"101","name":"dns","node":"pve1","status":"stopped"},{"type":"qemu","vmid":9000,"name":"debian","node":"pve1","status":"stopped","template":1}]`,
		"/nodes/pve1/qemu/100/status/current":                                       `{"name":"web","status":"running"}`,
		"/nodes/pve1/lxc/101/status/current":                                        `{"name":"dns","status":"stopped"}`,
		"/nodes/pve1/qemu/9000/status/current":                                      `{"name":"debian","status":"stopped"}`,
		"/nodes/pve1/qemu/100/config":                                               `{"name":"web","cipassword":"hunter2","memory":"2048"}`,
		"/nodes/pve1/qemu/100/pending":                                              `[{"key":"memory","value":2048,"pending":4096}]`,
		"/nodes/pve1/qemu/100/cloudinit/dump":                                       `"#cloud-config\nuser: me\npassword: $5$hash\nchpasswd:\n  expire: False"`,
		"/nodes/pve1/qemu/100/agent/network-get-interfaces":                         `{"result":[{"name":"lo"},{"name":"eth0","hardware-address":"aa","ip-addresses":[{"ip-address":"192.0.2.10","prefix":24}]}]}`,
		"/nodes/pve1/qemu/100/rrddata":                                              `[{"time":1,"cpu":0.1},{"time":2,"cpu":0.3},{"time":3}]`,
		"/nodes/pve1/tasks/" + strings.ReplaceAll(upid, "!", "%21") + "/status":     `{"status":"stopped","exitstatus":"OK"}`,
		"/nodes/pve1/tasks/" + strings.ReplaceAll(failedID, "!", "%21") + "/status": `{"status":"stopped","exitstatus":"snapshot feature is not available"}`,
		"/nodes/pve1/tasks/" + strings.ReplaceAll(failedID, "!", "%21") + "/log":    `[{"n":1,"t":"line one"},{"n":2,"t":"TASK ERROR"}]`,
	}
	key := path
	if typ := r.URL.Query().Get("type"); typ != "" && path == "/cluster/resources" {
		key += "?type=" + typ
	}
	for k, v := range answers {
		if k == key || strings.ReplaceAll(k, "%21", "!") == key {
			_, _ = io.WriteString(w, `{"data":`+v+`}`)
			return
		}
	}
	w.WriteHeader(http.StatusNotImplemented)
}

func (f *fake) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.changes)
}

// connect starts a server in front of a fake Proxmox and returns a client's session.
func connect(t *testing.T, change func(*Options)) (*mcp.ClientSession, *fake) {
	t.Helper()
	f := &fake{}
	pve := httptest.NewServer(f)
	t.Cleanup(pve.Close)
	catalog, err := api.Load()
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Catalog: catalog, Mode: api.Admin, Version: "test", Log: slog.New(slog.DiscardHandler)}
	if change != nil {
		change(&o)
	}
	o.Client, err = proxmox.NewClient(proxmox.Config{URL: pve.URL, TokenID: "mcp@pve!test", TokenSecret: "secret", ReadOnly: o.Mode == api.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, f
}

func call(t *testing.T, s *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err.Error(), false
	}
	var b strings.Builder
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String(), !res.IsError
}

func toolNames(t *testing.T, s *mcp.ClientSession) []string {
	t.Helper()
	var names []string
	for tool, err := range s.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, tool.Name)
	}
	return names
}

func TestToolsPerMode(t *testing.T) {
	for mode, want := range map[api.Mode]struct {
		count    int
		has, not []string
	}{
		api.ReadOnly: {16, []string{"list_guests", "api_read"}, []string{"start_guest", "api_write", "api_delete"}},
		api.Operate:  {23, []string{"start_guest", "api_write"}, []string{"delete_guest", "api_delete"}},
		api.Manage:   {31, []string{"delete_guest", "api_delete"}, []string{"upload_file"}},
		api.Admin:    {31, []string{"api_delete"}, nil},
	} {
		t.Run(mode.String(), func(t *testing.T) {
			s, _ := connect(t, func(o *Options) { o.Mode = mode })
			names := toolNames(t, s)
			if len(names) != want.count {
				t.Errorf("%d tools, want %d: %v", len(names), want.count, names)
			}
			for _, n := range want.has {
				if !slices.Contains(names, n) {
					t.Errorf("%s is missing", n)
				}
			}
			for _, n := range want.not {
				if slices.Contains(names, n) {
					t.Errorf("%s must not be offered", n)
				}
			}
		})
	}
}

func TestAPITools(t *testing.T) {
	s, f := connect(t, func(o *Options) { o.APITools = []string{"all"} })
	if n := len(toolNames(t, s)); n < 700 {
		t.Errorf("only %d tools with every API call", n)
	}
	if out, ok := call(t, s, "get_version", nil); !ok || !strings.Contains(out, "9.3.1") {
		t.Errorf("get_version: %s", out)
	}
	if out, ok := call(t, s, "post_node_qemu_vmid_status_stop", map[string]any{"node": "pve1", "vmid": 100, "confirm": "wrong"}); ok {
		t.Errorf("stopped without the right confirm: %s", out)
	}
	if out, ok := call(t, s, "post_node_qemu_vmid_status_stop", map[string]any{"node": "pve1", "vmid": 100, "confirm": "web"}); !ok {
		t.Errorf("stop: %s", out)
	}
	if got := f.recorded(); len(got) != 1 {
		t.Errorf("changes: %v", got)
	}
	s, _ = connect(t, func(o *Options) { o.Mode, o.APITools = api.ReadOnly, []string{"pools"} })
	names := toolNames(t, s)
	if !slices.Contains(names, "get_pools") || slices.Contains(names, "post_pools") || slices.Contains(names, "get_version") {
		t.Errorf("read-only pools tools: %v", names)
	}
}

func TestReading(t *testing.T) {
	s, _ := connect(t, nil)
	for _, tt := range []struct {
		tool      string
		args      map[string]any
		want, not string
	}{
		{"get_cluster_status", nil, `"quorate":true`, ""},
		{"get_ceph_status", nil, `"details":["osd.1 is slow"]`, ""},
		{"get_ceph_status", nil, `"osds":[{"name":"osd.1","host":"pve2"`, "note"},
		{"list_guests", map[string]any{"tag": "prod"}, `"memory_used_gib":1`, "dns"},
		{"list_guests", map[string]any{"templates": true}, "debian", "web"},
		{"get_guest", map[string]any{"vmid": 100}, "[redacted]", "hunter2"},
		{"get_guest_addresses", map[string]any{"vmid": 100}, "192.0.2.10/24", ""},
		{"list_tasks", map[string]any{"errors_only": true}, "no space", "qmstart"},
		{"get_task", map[string]any{"task": failedID}, "TASK ERROR", ""},
		{"get_metrics", map[string]any{"vmid": 100}, `"average":0.2`, ""},
		{"api_read", map[string]any{"path": "/nodes/pve1/qemu/100/cloudinit/dump", "params": map[string]any{"type": "user"}}, "user: me", "$5$hash"},
		{"api_read", map[string]any{"path": "/cluster/tasks", "fields": []string{"type"}, "limit": 1}, `"total":2`, "starttime"},
		{"list_backup_jobs", nil, `"guests_without_job":[{"vmid":101,"name":"dns","type":"lxc"}]`, ""},
		{"find_api_calls", map[string]any{"query": "zfs"}, "/disks/zfs", ""},
		{"describe_api_call", map[string]any{"method": "DELETE", "path": "/nodes/{node}/qemu/{vmid}"}, "exact name", ""},
	} {
		out, ok := call(t, s, tt.tool, tt.args)
		if !ok || !strings.Contains(out, tt.want) || (tt.not != "" && strings.Contains(out, tt.not)) {
			t.Errorf("%s %v = %s; want %q and not %q", tt.tool, tt.args, out, tt.want, tt.not)
		}
	}
}

// Mistakes get an answer that helps to correct them, not an empty result.
func TestReadingMistakes(t *testing.T) {
	s, _ := connect(t, nil)
	for _, tt := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_guests", map[string]any{"node": "pve9"}, "the nodes are: pve1"},
		{"list_guests", map[string]any{"status": "Running"}, "running or stopped"},
		{"list_storage", map[string]any{"node": "pve9"}, "the nodes are: pve1"},
		{"api_read", map[string]any{"path": "/nodes/pve1/status"}, "small (0.0 KB)"},
		{"api_read", map[string]any{"path": "/nodes/pve1/status", "fields": []string{"smal"}}, "it has: large, small"},
	} {
		if out, ok := call(t, s, tt.tool, tt.args); ok || !strings.Contains(out, tt.want) {
			t.Errorf("%s %v = %v %s; want an error with %q", tt.tool, tt.args, ok, out, tt.want)
		}
	}
	if out, ok := call(t, s, "api_read", map[string]any{"path": "/nodes/pve1/status", "fields": []string{"small"}}); !ok || !strings.Contains(out, `"small":1`) {
		t.Errorf("one field of a large result = %s", out)
	}
}

func TestChanging(t *testing.T) {
	s, f := connect(t, nil)
	for _, tt := range []struct {
		tool   string
		args   map[string]any
		ok     bool
		out    string
		change string // what reaches Proxmox; empty for nothing
	}{
		{"start_guest", map[string]any{"vmid": 101}, true, "succeeded", "POST /nodes/pve1/lxc/101/status/start "},
		{"start_guest", map[string]any{"vmid": 999}, false, "no guest with ID 999", ""},
		{"stop_guest", map[string]any{"vmid": 100, "confirm": "dns"}, false, "exact name", ""},
		{"stop_guest", map[string]any{"vmid": 100, "confirm": "web"}, true, "succeeded", "POST /nodes/pve1/qemu/100/status/stop "},
		{"create_snapshot", map[string]any{"vmid": 100, "snapshot": "a"}, false, "TASK ERROR", "POST /nodes/pve1/qemu/100/snapshot snapname=a"},
		{"clone_guest", map[string]any{"vmid": 9000, "name": "new"}, true, `"new_vmid":105`, "POST /nodes/pve1/qemu/9000/clone full=1&name=new&newid=105"},
		{"update_guest", map[string]any{"vmid": 100, "memory_mib": 4096}, true, "pending_until_reboot", "PUT /nodes/pve1/qemu/100/config memory=4096"},
		{"update_guest", map[string]any{"vmid": 100}, false, "at least one", ""},
		{"delete_guest", map[string]any{"vmid": 100, "confirm": "web"}, false, "is running", ""},
		{"delete_guest", map[string]any{"vmid": 101, "confirm": "dns", "purge": true}, true, "succeeded", "DELETE /nodes/pve1/lxc/101 purge=1"},
		{"rollback_snapshot", map[string]any{"vmid": 100, "snapshot": "../x", "confirm": "web"}, false, "not valid", ""},
		{"api_write", map[string]any{"method": "POST", "path": "/pools", "params": map[string]any{"poolid": "dev"}}, true, "done", "POST /pools poolid=dev"},
		{"api_write", map[string]any{"method": "DELETE", "path": "/pools"}, false, "POST or PUT", ""},
		{"api_write", map[string]any{"method": "POST", "path": "/nodes/pve1/status", "params": map[string]any{"command": "reboot"}}, false, "value of node", ""},
		{"api_write", map[string]any{"method": "POST", "path": "/nodes/pve1/status", "params": map[string]any{"command": "reboot"}, "confirm": "pve1"}, true, "succeeded", "POST /nodes/pve1/status command=reboot"},
		{"api_write", map[string]any{"method": "POST", "path": "/nodes/pve1/qemu", "params": map[string]any{"vmid": 100, "archive": "x", "force": true}}, false, "exact name", ""},
		{"api_delete", map[string]any{"path": "/pools/dev", "confirm": "prod"}, false, "value of poolid", ""},
		{"api_delete", map[string]any{"path": "/nodes/pve1/qemu/100", "confirm": "100"}, false, "exact name", ""},
		{"api_write", map[string]any{"method": "PUT", "path": "/access/password"}, false, "refuses API tokens", ""},
	} {
		before := len(f.recorded())
		out, ok := call(t, s, tt.tool, tt.args)
		if ok != tt.ok || !strings.Contains(out, tt.out) {
			t.Errorf("%s %v = %v %s; want %v with %q", tt.tool, tt.args, ok, out, tt.ok, tt.out)
		}
		got := strings.Join(f.recorded()[before:], "\n")
		if got != tt.change {
			t.Errorf("%s %v sent %q, want %q", tt.tool, tt.args, got, tt.change)
		}
	}
}

func TestModeLimitsAPICalls(t *testing.T) {
	s, f := connect(t, func(o *Options) { o.Mode = api.Operate })
	if out, ok := call(t, s, "api_write", map[string]any{"method": "POST", "path": "/nodes/pve1/lxc/101/status/start"}); !ok {
		t.Errorf("start through the API: %s", out)
	}
	for _, path := range []string{"/pools", "/nodes/pve1/qemu/100/agent/exec"} {
		if out, ok := call(t, s, "api_write", map[string]any{"method": "POST", "path": path}); ok || !strings.Contains(out, "mode") {
			t.Errorf("operate mode allowed POST %s: %s", path, out)
		}
	}
	if out, ok := call(t, s, "api_read", map[string]any{"path": "/nodes/pve1/qemu/100/agent/file-read", "params": map[string]any{"file": "/etc/shadow"}}); ok || !strings.Contains(out, "admin mode") {
		t.Errorf("operate mode read a guest's file: %s", out)
	}
	if n := len(f.recorded()); n != 1 {
		t.Errorf("%d changes reached Proxmox, want 1", n)
	}
}

func TestUpload(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.iso"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, f := connect(t, func(o *Options) { o.UploadDir = dir })
	args := map[string]any{"node": "pve1", "storage": "local", "content": "iso", "file": "a.iso"}
	if out, ok := call(t, s, "upload_file", args); !ok {
		t.Errorf("upload: %s", out)
	}
	if got := f.recorded(); len(got) != 1 || !strings.Contains(got[0], "file=a.iso%3Adata") {
		t.Errorf("sent %v", got)
	}
	args["file"] = "../server.go"
	if out, ok := call(t, s, "upload_file", args); ok {
		t.Errorf("uploaded a file from outside the directory: %s", out)
	}
}

func TestSecretsStayOutOfLogs(t *testing.T) {
	var logs strings.Builder
	s, _ := connect(t, func(o *Options) { o.Log = slog.New(slog.NewTextHandler(&logs, nil)) })
	call(t, s, "api_write", map[string]any{"method": "PUT", "path": "/nodes/pve1/qemu/100/config", "params": map[string]any{"cipassword": "hunter2", "ciuser": "me"}})
	if strings.Contains(logs.String(), "hunter2") || !strings.Contains(logs.String(), "ciuser:me") {
		t.Errorf("logs: %s", logs.String())
	}
}

func TestHTTP(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	s := mcp.NewServer(&mcp.Implementation{Name: "x", Version: "1"}, nil)
	srv := httptest.NewServer(Handler(s, token, slog.New(slog.DiscardHandler)))
	defer srv.Close()
	for _, tt := range []struct {
		name, method, path, auth, origin string
		want                             int
	}{
		{"health needs no token", "GET", "/healthz", "", "", 200},
		{"no token", "POST", "/mcp", "", "", 401},
		{"wrong token", "POST", "/mcp", "Bearer " + token + "x", "", 401},
		{"another site", "POST", "/mcp", "Bearer " + token, "https://evil.example", 403},
		{"right token", "POST", "/mcp", "Bearer " + token, "", 200},
	} {
		body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
		req, _ := http.NewRequestWithContext(t.Context(), tt.method, srv.URL+tt.path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if tt.auth != "" {
			req.Header.Set("Authorization", tt.auth)
		}
		if tt.origin != "" {
			req.Header.Set("Origin", tt.origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, resp.StatusCode, tt.want)
		}
	}
}
