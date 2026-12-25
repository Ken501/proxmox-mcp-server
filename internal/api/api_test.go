package api

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func load(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSchema(t *testing.T) {
	c := load(t)
	if n := len(c.Schema().Endpoints); n < 600 {
		t.Fatalf("only %d calls in the schema", n)
	}
	valid := regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	key := regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	names := map[string]string{}
	bare := []string{"POST /cluster/ha/status/arm-ha"} // changes that take no parameters
	for _, e := range c.Schema().Endpoints {
		name := e.ToolName()
		if !valid.MatchString(name) {
			t.Errorf("%s: tool name %q is not valid", e, name)
		}
		if other, ok := names[name]; ok {
			t.Errorf("%s and %s share the tool name %s", e, other, name)
		}
		names[name] = e.String()
		if (e.Method == "POST" || e.Method == "PUT") && len(e.Params) == 0 && !slices.Contains(bare, e.String()) {
			t.Errorf("%s has no parameters: did the generator miss them?", e)
		}
		for p := range e.InputSchema()["properties"].(map[string]any) {
			if !key.MatchString(p) {
				t.Errorf("%s: parameter %q is not a valid property name", e, p)
			}
			if p == "confirm" || p == "wait_seconds" {
				t.Errorf("%s: parameter %q clashes with the server's own", e, p)
			}
		}
	}
}

func TestMode(t *testing.T) {
	c := load(t)
	for call, want := range map[string]Mode{
		"GET /nodes":                                              ReadOnly,
		"GET /nodes/{node}/qemu/{vmid}/config":                    ReadOnly,
		"GET /nodes/{node}/qemu/{vmid}/agent/file-read":           Admin,
		"GET /nodes/{node}/qemu/{vmid}/agent/exec-status":         Admin,
		"GET /nodes/{node}/query-url-metadata":                    Manage,
		"POST /nodes/{node}/qemu/{vmid}/status/start":             Operate,
		"POST /nodes/{node}/lxc/{vmid}/snapshot":                  Operate,
		"POST /nodes/{node}/vzdump":                               Operate,
		"POST /nodes/{node}/qemu":                                 Manage,
		"PUT /nodes/{node}/qemu/{vmid}/config":                    Manage,
		"DELETE /nodes/{node}/lxc/{vmid}":                         Manage,
		"POST /cluster/backup":                                    Manage,
		"DELETE /pools/{poolid}":                                  Manage,
		"POST /nodes/{node}/qemu/{vmid}/agent/exec":               Admin,
		"POST /nodes/{node}/qemu/{vmid}/agent":                    Admin,
		"POST /nodes/{node}/qemu/{vmid}/monitor":                  Admin,
		"PUT /nodes/{node}/qemu/{vmid}/firewall/options":          Admin,
		"POST /nodes/{node}/status":                               Admin,
		"PUT /access/acl":                                         Admin,
		"POST /access/users/{userid}/token/{tokenid}":             Admin,
		"POST /storage":                                           Admin,
		"DELETE /nodes/{node}/storage/{storage}/content/{volume}": Manage,
		"PUT /nodes/{node}/network":                               Admin,
	} {
		method, path, _ := strings.Cut(call, " ")
		e, _, err := c.Match(method, path)
		if err != nil {
			t.Error(err)
			continue
		}
		if got := e.Mode(); got != want {
			t.Errorf("%s needs %s, want %s", call, got, want)
		}
	}
	for _, e := range c.Schema().Endpoints {
		if e.Method != "GET" && e.Mode() == ReadOnly {
			t.Errorf("%s changes something but is allowed in read-only mode", e)
		}
		if e.Method == "DELETE" && (!e.Dangerous() || e.Mode() < Manage) {
			t.Errorf("%s deletes without confirm or in operate mode", e)
		}
	}
	if e := (Endpoint{Method: "POST", Path: "/something/new"}); e.Mode() != Admin {
		t.Error("an unknown call must need admin mode")
	}
}

func TestMatch(t *testing.T) {
	c := load(t)
	for _, tt := range []struct{ method, path, want string }{
		{"get", "/nodes/pve1/qemu/100/config", "GET /nodes/{node}/qemu/{vmid}/config"},
		{"GET", "/api2/json/version/", "GET /version"},
		{"GET", "nodes/{node}/status", "GET /nodes/{node}/status"},
		{"GET", "/nodes/pve1/storage/local/content", "GET /nodes/{node}/storage/{storage}/content"},
		{"DELETE", "/nodes/pve1/storage/local/content/local:iso%2Fx.iso", "DELETE /nodes/{node}/storage/{storage}/content/{volume}"},
	} {
		e, _, err := c.Match(tt.method, tt.path)
		if err != nil || e.String() != tt.want {
			t.Errorf("Match(%s %s) = %s, %v; want %s", tt.method, tt.path, e, err, tt.want)
		}
	}
	for _, path := range []string{"/nope", "/nodes//qemu", "/nodes/pve1/storage/local/content/local:iso/x.iso"} {
		if e, _, err := c.Match("GET", path); err == nil {
			t.Errorf("Match(%s) = %s, want an error", path, e)
		}
	}
	if _, _, err := c.Match("DELETE", "/version"); err == nil || !strings.Contains(err.Error(), "GET /version") {
		t.Errorf("a wrong method should name the right one, got %v", err)
	}
}

func TestBuild(t *testing.T) {
	c := load(t)
	for _, tt := range []struct {
		name, method, path string
		params             map[string]any
		wantPath, wantForm string
		wantErr            string
	}{
		{name: "values in the path", method: "PUT", path: "/nodes/pve1/qemu/100/config", params: map[string]any{"cores": 4.0, "onboot": true},
			wantPath: "/nodes/pve1/qemu/100/config", wantForm: "cores=4&onboot=1"},
		{name: "values in params", method: "GET", path: "/nodes/{node}/qemu/{vmid}/config", params: map[string]any{"node": "pve1", "vmid": 100.0},
			wantPath: "/nodes/pve1/qemu/100/config"},
		{name: "slash in a value", method: "DELETE", path: "/nodes/pve1/storage/local/content/{volume}", params: map[string]any{"volume": "local:iso/x.iso"},
			wantPath: "/nodes/pve1/storage/local/content/local:iso%2Fx.iso"},
		{name: "indexed parameter", method: "PUT", path: "/nodes/pve1/qemu/100/config", params: map[string]any{"net0": "virtio,bridge=vmbr0"},
			wantPath: "/nodes/pve1/qemu/100/config", wantForm: "net0=virtio%2Cbridge%3Dvmbr0"},
		{name: "list for an array", method: "POST", path: "/nodes/pve1/qemu/100/agent/exec", params: map[string]any{"command": []any{"ls", "-l"}},
			wantPath: "/nodes/pve1/qemu/100/agent/exec", wantForm: "command=ls&command=-l"},
		{name: "list for a string", method: "POST", path: "/nodes/pve1/startall", params: map[string]any{"vms": []any{100.0, 101.0}},
			wantPath: "/nodes/pve1/startall", wantForm: "vms=100%2C101"},
		{name: "SSH keys are encoded twice", method: "PUT", path: "/nodes/pve1/qemu/100/config", params: map[string]any{"sshkeys": "ssh-ed25519 A+B me"},
			wantPath: "/nodes/pve1/qemu/100/config", wantForm: "sshkeys=ssh-ed25519%2520A%252BB%2520me"},
		{name: "parameters that depend on a type", method: "POST", path: "/storage", params: map[string]any{"storage": "x", "type": "dir", "path": "/srv"},
			wantPath: "/storage", wantForm: "path=%2Fsrv&storage=x&type=dir"},
		{name: "unknown parameter", method: "GET", path: "/version", params: map[string]any{"x": 1.0}, wantErr: `unknown parameter "x"`},
		{name: "index is not a number", method: "PUT", path: "/nodes/pve1/qemu/100/config", params: map[string]any{"net[n]": "x"}, wantErr: "unknown parameter"},
		{name: "missing parameter", method: "POST", path: "/nodes/pve1/qemu/100/snapshot", wantErr: `missing required parameter "snapname"`},
		{name: "missing path value", method: "GET", path: "/nodes/{node}/status", wantErr: `missing required parameter "node"`},
		{name: "path traversal", method: "GET", path: "/nodes/{node}/status", params: map[string]any{"node": ".."}, wantErr: "not valid"},
		{name: "wrong type", method: "PUT", path: "/nodes/pve1/qemu/100/config", params: map[string]any{"cores": "many"}, wantErr: "not an integer"},
		{name: "wrong enum", method: "GET", path: "/nodes/pve1/rrddata", params: map[string]any{"timeframe": "century"}, wantErr: "not one of"},
		{name: "below the minimum", method: "PUT", path: "/nodes/pve1/qemu/100/config", params: map[string]any{"cores": 0.0}, wantErr: "minimum"},
		{name: "object", method: "PUT", path: "/nodes/pve1/qemu/100/config", params: map[string]any{"net0": map[string]any{}}, wantErr: "key=value"},
		{name: "contradiction", method: "GET", path: "/nodes/pve1/status", params: map[string]any{"node": "pve2"}, wantErr: "in the path but"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, vars, err := c.Match(tt.method, tt.path)
			if err != nil {
				t.Fatal(err)
			}
			r, err := e.Build(vars, tt.params)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want one with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || r.Path != tt.wantPath || r.Values.Encode() != tt.wantForm {
				t.Fatalf("got %q %q, %v; want %q %q", r.Path, r.Values.Encode(), err, tt.wantPath, tt.wantForm)
			}
		})
	}
}

func TestDangerousWith(t *testing.T) {
	c := load(t)
	e, vars, err := c.Match("POST", "/nodes/pve1/qemu")
	if err != nil {
		t.Fatal(err)
	}
	for force, want := range map[bool]bool{true: true, false: false} {
		r, err := e.Build(vars, map[string]any{"vmid": 100.0, "force": force})
		if err != nil {
			t.Fatal(err)
		}
		if got := e.DangerousWith(r.Values); got != want {
			t.Errorf("creating a VM with force=%v is dangerous: %v, want %v", force, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	c := load(t)
	if got := c.Find("firewall rules", "POST", Admin); len(got) == 0 || !strings.Contains(got[0].Path, "firewall/rules") {
		t.Errorf("firewall rules found %v", got)
	}
	if got := c.Find("wipedisk", "", Admin); len(got) != 0 {
		t.Errorf("a call that refuses tokens was found: %v", got)
	}
	for _, e := range c.Find("qemu", "", Operate) {
		if e.Mode() > Operate {
			t.Errorf("%s was offered in operate mode", e)
		}
	}
}
