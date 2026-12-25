package proxmox

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Number is a number the API sends either as a JSON number or as a string.
type Number float64

// UnmarshalJSON accepts 1, "1", "", true and null.
func (n *Number) UnmarshalJSON(b []byte) error {
	switch s := string(bytes.Trim(b, `"`)); s {
	case "", "null", "false":
		*n = 0
	case "true":
		*n = 1
	default:
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return fmt.Errorf("%q is not a number", s)
		}
		*n = Number(f)
	}
	return nil
}

// Resource is an entry of /cluster/resources: a guest, a node or a storage.
type Resource struct {
	Type       string `json:"type"` // qemu, lxc, node, storage, ...
	Node       string `json:"node"`
	Status     string `json:"status"`
	VMID       Number `json:"vmid"`
	Name       string `json:"name"`
	Template   Number `json:"template"`
	Tags       string `json:"tags"`
	Pool       string `json:"pool"`
	Lock       string `json:"lock"`
	Uptime     Number `json:"uptime"`
	CPU        Number `json:"cpu"`
	MaxCPU     Number `json:"maxcpu"`
	Mem        Number `json:"mem"`
	MaxMem     Number `json:"maxmem"`
	Disk       Number `json:"disk"`
	MaxDisk    Number `json:"maxdisk"`
	Storage    string `json:"storage"`
	PluginType string `json:"plugintype"`
	Content    string `json:"content"`
	Shared     Number `json:"shared"`
}

// Path returns the API path of a guest.
func (r Resource) Path() string {
	return fmt.Sprintf("/nodes/%s/%s/%d", url.PathEscape(r.Node), r.Type, int(r.VMID))
}

// Resources lists the cluster resources of a type (vm, node or storage) the token may see.
func (c *Client) Resources(ctx context.Context, typ string) ([]Resource, error) {
	var rs []Resource
	err := c.Get(ctx, "/cluster/resources", url.Values{"type": {typ}}, &rs)
	return rs, err
}

// Guest finds a VM or container by its ID and reads its live status. The cluster's list
// alone lags by about ten seconds, and new guests have no name in it.
func (c *Client) Guest(ctx context.Context, vmid int) (Resource, error) {
	rs, err := c.Resources(ctx, "vm")
	if err != nil {
		return Resource{}, err
	}
	for _, r := range rs {
		if int(r.VMID) == vmid && (r.Type == "qemu" || r.Type == "lxc") {
			return r, c.Get(ctx, r.Path()+"/status/current", nil, &r)
		}
	}
	return Resource{}, fmt.Errorf("no guest with ID %d, or the API token may not see it", vmid)
}

// TaskStatus is the state of a Proxmox task.
type TaskStatus struct {
	Status     string `json:"status"` // running or stopped
	ExitStatus string `json:"exitstatus"`
	Type       string `json:"type"`
	ID         string `json:"id"`
	Node       string `json:"node"`
	User       string `json:"user"`
	StartTime  Number `json:"starttime"`
}

// Done reports whether the task has stopped.
func (t TaskStatus) Done() bool { return t.Status == "stopped" }

// Failed reports whether the task stopped with an error. Warnings are not errors.
func (t TaskStatus) Failed() bool {
	return t.Done() && t.ExitStatus != "OK" && !strings.HasPrefix(t.ExitStatus, "WARNINGS")
}

// Task IDs look like UPID:pve1:000A1B2C:0123ABCD:6702F1C0:qmclone:9000:user@pve!token:
var upidPattern = regexp.MustCompile(`^UPID:([A-Za-z0-9][A-Za-z0-9-]*):[0-9A-Fa-f]+:[0-9A-Fa-f]+:[0-9A-Fa-f]+:[^:\s]+:[^:\s]*:[^:\s]+:$`)

// IsTask reports whether s is a task ID.
func IsTask(s string) bool { return upidPattern.MatchString(s) }

func taskPath(upid string) (string, error) {
	m := upidPattern.FindStringSubmatch(upid)
	if m == nil {
		return "", fmt.Errorf("%q is not a task ID (UPID:...)", upid)
	}
	return "/nodes/" + m[1] + "/tasks/" + url.PathEscape(upid), nil
}

// TaskStatus reads the status of a task.
func (c *Client) TaskStatus(ctx context.Context, upid string) (TaskStatus, error) {
	path, err := taskPath(upid)
	if err != nil {
		return TaskStatus{}, err
	}
	var ts TaskStatus
	err = c.Get(ctx, path+"/status", nil, &ts)
	return ts, err
}

// TaskLog returns the last lines of a task's log.
func (c *Client) TaskLog(ctx context.Context, upid string, lines int) ([]string, error) {
	path, err := taskPath(upid)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Text string `json:"t"`
	}
	// The API counts lines from the start; limit=0 returns them all.
	if err := c.Get(ctx, path+"/log", url.Values{"limit": {"0"}}, &entries); err != nil {
		return nil, err
	}
	entries = entries[max(0, len(entries)-lines):]
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Text)
	}
	return out, nil
}

// WaitTask polls a task until it stops or wait has passed, and returns its last status.
func (c *Client) WaitTask(ctx context.Context, upid string, wait time.Duration) (TaskStatus, error) {
	deadline := time.Now().Add(wait)
	for delay := 250 * time.Millisecond; ; delay = min(delay*2, 2*time.Second) {
		ts, err := c.TaskStatus(ctx, upid)
		if err != nil || ts.Done() || time.Now().Add(delay).After(deadline) {
			return ts, err
		}
		select {
		case <-ctx.Done():
			return ts, ctx.Err()
		case <-time.After(delay):
		}
	}
}
