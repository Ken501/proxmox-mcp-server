//go:build e2e

// Package e2e runs the server against a real Proxmox VE, with the users and permissions
// that docs/setups describes. run.sh starts Proxmox and the tests.
package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var server string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "e2e")
	if err != nil {
		panic(err)
	}
	server = filepath.Join(dir, "server")
	if runtime.GOOS == "windows" {
		server += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", server, "../..").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type client struct {
	*testing.T
	session *mcp.ClientSession
}

// connect starts the server over stdio with the token of a documented setup.
func connect(t *testing.T, setup, mode string) client {
	t.Helper()
	var id, secret string
	for line := range strings.Lines(os.Getenv("E2E_TOKENS")) {
		if f := strings.Fields(line); len(f) == 3 && f[0] == setup {
			id, secret = f[1], f[2]
		}
	}
	cmd := exec.Command(server, "--mode", mode, "--log-level", "error")
	cmd.Env = append(os.Environ(), "PROXMOX_URL="+os.Getenv("E2E_URL"), "PROXMOX_TOKEN_ID="+id, "PROXMOX_TOKEN_SECRET="+secret, "PROXMOX_CA_FILE=ca.pem")
	cmd.Stderr = os.Stderr
	s, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return client{t, s}
}

type args = map[string]any

// call runs a tool and checks that it succeeds, or fails, with a text in the result.
func (c client) call(ok bool, want, tool string, a args) {
	c.Helper()
	res, err := c.session.CallTool(c.Context(), &mcp.CallToolParams{Name: tool, Arguments: a})
	if err != nil {
		if ok || !strings.Contains(err.Error(), want) {
			c.Errorf("%s %v: %v", tool, a, err)
		}
		return
	}
	var text string
	for _, x := range res.Content {
		if t, isText := x.(*mcp.TextContent); isText {
			text += t.Text
		}
	}
	if res.IsError == ok || !strings.Contains(text, want) {
		c.Errorf("%s %v = %s; want success %v with %q", tool, a, text, ok, want)
	}
}

func (c client) works(want, tool string, a args) { c.Helper(); c.call(true, want, tool, a) }
func (c client) fails(want, tool string, a args) { c.Helper(); c.call(false, want, tool, a) }

func TestReadOnlySetup(t *testing.T) {
	c := connect(t, "readonly", "read-only")
	c.works(`"online":true`, "get_cluster_status", nil)
	c.works(`"name":"pve1"`, "list_nodes", nil)
	c.works(`"vmid":200`, "list_guests", nil)
	c.works(`"cipassword":"[redacted]"`, "get_guest", args{"vmid": 300})
	c.works(`"storage":"local"`, "list_storage", nil)
	c.works("guests_without_job", "list_backup_jobs", nil)
	c.works("qmcreate", "list_tasks", args{"node": "pve1"})
	c.works(`"samples"`, "get_metrics", args{"node": "pve1"})
	c.works("PVEAuditor", "api_read", args{"path": "/access/acl"})
	c.fails("unknown tool", "start_guest", args{"vmid": 200})

	// Even a server in admin mode can't change anything with this token.
	c = connect(t, "readonly", "admin")
	c.fails("403", "start_guest", args{"vmid": 200})
	c.fails("403", "api_write", args{"method": "POST", "path": "/pools", "params": args{"poolid": "x"}})
}

func TestDevSetup(t *testing.T) {
	c := connect(t, "dev", "manage")
	c.works(`"vmid":300`, "list_guests", nil)
	c.works(`"name":"dev1"`, "get_guest", args{"vmid": 300})
	c.works("succeeded", "create_snapshot", args{"vmid": 300, "snapshot": "before"})
	c.works("done", "update_guest", args{"vmid": 300, "cores": 2, "tags": "test"})
	c.works(`"name":"before"`, "list_snapshots", args{"vmid": 300})
	c.fails("exact name", "rollback_snapshot", args{"vmid": 300, "snapshot": "before", "confirm": "prod"})
	c.works("succeeded", "rollback_snapshot", args{"vmid": 300, "snapshot": "before", "confirm": "dev1"})
	c.works("succeeded", "delete_snapshot", args{"vmid": 300, "snapshot": "before", "confirm": "dev1"})
	c.works("succeeded", "resize_disk", args{"vmid": 300, "disk": "scsi0", "size": "+1G"})
	c.works("succeeded", "clone_guest", args{"vmid": 300, "name": "copy", "new_vmid": 310, "pool": "dev"})
	c.works("done", "api_write", args{"method": "PUT", "path": "/nodes/pve1/qemu/310/config", "params": args{"sshkeys": "ssh-ed25519 " + key + " a@example.com"}})
	c.works("succeeded", "delete_guest", args{"vmid": 310, "confirm": "copy"})
	c.works("succeeded", "api_write", args{"method": "POST", "path": "/nodes/pve1/qemu", "params": args{"vmid": 320, "name": "new", "memory": 128, "pool": "dev"}})
	c.works("succeeded", "create_backup", args{"vmid": 320, "storage": "local"})
	c.works(`"vmid":320`, "list_storage_content", args{"node": "pve1", "storage": "local", "content": "backup"})
	c.works("succeeded", "start_guest", args{"vmid": 300})
	c.works(`"status":"running"`, "get_guest", args{"vmid": 300})
	c.fails("is running", "delete_guest", args{"vmid": 300, "confirm": "dev1"})
	c.works("succeeded", "stop_guest", args{"vmid": 300, "confirm": "dev1"})

	// Everything outside the pool is out of reach.
	c.fails("may not see it", "start_guest", args{"vmid": 200})
	c.fails("403", "api_write", args{"method": "POST", "path": "/nodes/pve1/qemu/200/status/start"})
	c.fails("403", "clone_guest", args{"vmid": 300, "name": "outside"})
	c.fails("403", "api_write", args{"method": "POST", "path": "/nodes/pve1/qemu", "params": args{"vmid": 330, "name": "outside"}})
	c.fails("admin mode", "api_write", args{"method": "POST", "path": "/access/users", "params": args{"userid": "x@pve"}})
}

func TestAdminSetup(t *testing.T) {
	c := connect(t, "admin", "admin")
	c.works("done", "api_write", args{"method": "POST", "path": "/access/users", "params": args{"userid": "x@pve"}})
	c.works(`"value"`, "api_write", args{"method": "POST", "path": "/access/users/x@pve/token/ci"})
	c.fails("value of userid", "api_delete", args{"path": "/access/users/x@pve", "confirm": "yes"})
	c.works("done", "api_delete", args{"path": "/access/users/x@pve", "confirm": "x@pve"})
	c.works("done", "api_write", args{"method": "POST", "path": "/cluster/firewall/rules", "params": args{"type": "in", "action": "ACCEPT", "proto": "tcp", "dport": "22"}})
	c.works(`"dport":"22"`, "api_read", args{"path": "/cluster/firewall/rules"})
	c.works("done", "api_delete", args{"path": "/cluster/firewall/rules/0", "confirm": "0"})
	c.works("done", "api_write", args{"method": "POST", "path": "/cluster/backup", "params": args{"id": "nightly", "schedule": "02:00", "storage": "local", "vmid": "200"}})
	c.works("nightly", "list_backup_jobs", nil)
	c.works("done", "api_write", args{"method": "POST", "path": "/storage", "params": args{"storage": "extra", "type": "dir", "path": "/srv/extra", "content": "iso"}})
	c.works("done", "api_write", args{"method": "PUT", "path": "/storage/extra", "params": args{"content": "iso,vztmpl"}})
	c.works("extra", "api_read", args{"path": "/storage"})
	c.works("done", "api_delete", args{"path": "/storage/extra", "confirm": "extra"})
	c.fails("refuses API tokens", "api_write", args{"method": "PUT", "path": "/access/password"})
}

// key is the public half of a key pair nobody kept.
const key = "AAAAC3NzaC1lZDI1NTE5AAAAIAkHzY0Ex05zCyGSfj3ywiy/p0alWnm7RRYceDkt7aQa"
