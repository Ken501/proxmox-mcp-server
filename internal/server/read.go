package server

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Ken501/proxmox-mcp-server/internal/api"
	"github.com/Ken501/proxmox-mcp-server/internal/proxmox"
)

type noArgs struct{}

type guestArgs struct {
	VMID int `json:"vmid" jsonschema:"ID of the VM or container, from list_guests"`
}

func (t *tools) addRead() {
	ro := api.ReadOnly
	add(t, ro, reads, "get_cluster_status", "Cluster status",
		"Shows the cluster's name, quorum, Proxmox VE version and which nodes are online. Start here to check overall health; get_ceph_status has the health of Ceph storage.", t.clusterStatus)
	add(t, ro, reads, "get_ceph_status", "Ceph status",
		"Shows Ceph's health and what is wrong with it, its capacity and activity, and each OSD's state and latency, slowest first. Use it when storage or guests are slow.", t.cephStatus)
	add(t, ro, reads, "list_nodes", "List nodes",
		"Lists the nodes with their status, uptime, CPU, memory and root disk use.", t.listNodes)
	add(t, ro, reads, "list_guests", "List guests",
		"Lists virtual machines and containers with their ID, name, node, status and resource use. All filters are optional.", t.listGuests)
	add(t, ro, reads, "get_guest", "Guest details",
		"Shows one VM's or container's current status and its full configuration. Passwords are removed.", t.getGuest)
	add(t, ro, reads, "get_guest_addresses", "Guest IP addresses",
		"Shows the IP addresses of a running guest. VMs need the QEMU guest agent; containers don't.", t.guestAddresses)
	add(t, ro, reads, "list_snapshots", "List snapshots", "Lists a guest's snapshots, oldest first.", t.listSnapshots)
	add(t, ro, reads, "list_storage", "List storage",
		"Lists the storages of each node with their type, content types and free space.", t.listStorage)
	add(t, ro, reads, "list_storage_content", "List storage content",
		"Lists what a storage holds: backups, ISO images, container templates or guest disks. Newest first.", t.listStorageContent)
	add(t, ro, reads, "list_backup_jobs", "List backup jobs",
		"Lists the scheduled backup jobs, and the guests that no job covers.", t.listBackupJobs)
	add(t, ro, reads, "list_tasks", "List tasks",
		"Lists recent tasks such as backups, migrations and starts, newest first. Use errors_only to find failures.", t.listTasks)
	add(t, ro, reads, "get_task", "Task details",
		"Shows a task's status and the end of its log. Use it to find out why a task failed or whether it has finished.", t.getTask)
	add(t, ro, reads, "get_metrics", "Metrics",
		"Summarizes a node's or guest's CPU, memory, disk and network use over time: average, maximum and latest values. Give either node or vmid. CPU is a fraction (1 is 100%), memory is in bytes, traffic in bytes per second.", t.getMetrics)
}

func (t *tools) clusterStatus(ctx context.Context, _ noArgs) (any, error) {
	var version struct {
		Version string `json:"version"`
	}
	if err := t.pve.Get(ctx, "/version", nil, &version); err != nil {
		return nil, err
	}
	var entries []struct {
		Type    string         `json:"type"`
		Name    string         `json:"name"`
		Quorate proxmox.Number `json:"quorate"`
		Online  proxmox.Number `json:"online"`
		IP      string         `json:"ip"`
	}
	if err := t.pve.Get(ctx, "/cluster/status", nil, &entries); err != nil {
		return nil, err
	}
	type node struct {
		Name   string `json:"name"`
		Online bool   `json:"online"`
		IP     string `json:"ip,omitempty"`
	}
	out := struct {
		Cluster string `json:"cluster,omitempty"`
		Quorate *bool  `json:"quorate,omitempty"`
		Version string `json:"version"`
		Nodes   []node `json:"nodes"`
		Note    string `json:"note,omitempty"`
	}{Version: version.Version, Nodes: []node{}, Note: "A single node without a cluster, so quorum doesn't apply."}
	for _, e := range entries {
		switch e.Type {
		case "cluster":
			quorate := e.Quorate == 1
			out.Cluster, out.Quorate, out.Note = e.Name, &quorate, ""
		case "node":
			out.Nodes = append(out.Nodes, node{e.Name, e.Online == 1, e.IP})
		}
	}
	return out, nil
}

func (t *tools) listNodes(ctx context.Context, _ noArgs) (any, error) {
	rs, err := t.pve.Resources(ctx, "node")
	if err != nil {
		return nil, err
	}
	type node struct {
		Name          string  `json:"name"`
		Status        string  `json:"status"`
		Uptime        string  `json:"uptime,omitempty"`
		CPUs          int     `json:"cpus"`
		CPUPercent    float64 `json:"cpu_percent"`
		MemoryUsedGiB float64 `json:"memory_used_gib"`
		MemoryGiB     float64 `json:"memory_gib"`
		MemoryPercent float64 `json:"memory_percent"`
		RootPercent   float64 `json:"root_disk_percent"`
	}
	out := []node{}
	for _, r := range rs {
		out = append(out, node{
			Name: r.Node, Status: r.Status, Uptime: uptime(r.Uptime), CPUs: int(r.MaxCPU), CPUPercent: percent(r.CPU),
			MemoryUsedGiB: gib(r.Mem), MemoryGiB: gib(r.MaxMem), MemoryPercent: share(r.Mem, r.MaxMem),
			RootPercent: share(r.Disk, r.MaxDisk),
		})
	}
	slices.SortFunc(out, func(a, b node) int { return strings.Compare(a.Name, b.Name) })
	return map[string]any{"nodes": out}, nil
}

type listGuestsArgs struct {
	Node      string `json:"node,omitempty" jsonschema:"only guests on this node"`
	Type      string `json:"type,omitempty" jsonschema:"qemu for virtual machines or lxc for containers"`
	Status    string `json:"status,omitempty" jsonschema:"running or stopped"`
	Name      string `json:"name,omitempty" jsonschema:"only guests whose name contains this text"`
	Tag       string `json:"tag,omitempty" jsonschema:"only guests with this tag"`
	Pool      string `json:"pool,omitempty" jsonschema:"only guests in this resource pool"`
	Templates bool   `json:"templates,omitempty" jsonschema:"list templates instead of regular guests"`
}

type guestSummary struct {
	VMID          int      `json:"vmid"`
	Name          string   `json:"name"`
	Type          string   `json:"type"`
	Node          string   `json:"node"`
	Status        string   `json:"status"`
	Lock          string   `json:"lock,omitempty"`
	Uptime        string   `json:"uptime,omitempty"`
	CPUs          float64  `json:"cpus"`
	CPUPercent    float64  `json:"cpu_percent"`
	MemoryUsedGiB float64  `json:"memory_used_gib"`
	MemoryGiB     float64  `json:"memory_gib"`
	DiskGiB       float64  `json:"disk_gib"`
	Tags          []string `json:"tags,omitempty"`
	Pool          string   `json:"pool,omitempty"`
}

func summarize(r proxmox.Resource) guestSummary {
	return guestSummary{
		VMID: int(r.VMID), Name: r.Name, Type: r.Type, Node: r.Node, Status: r.Status, Lock: r.Lock,
		Uptime: uptime(r.Uptime), CPUs: float64(r.MaxCPU), CPUPercent: percent(r.CPU), MemoryUsedGiB: gib(r.Mem),
		MemoryGiB: gib(r.MaxMem), DiskGiB: gib(r.MaxDisk), Tags: split(r.Tags), Pool: r.Pool,
	}
}

func (t *tools) listGuests(ctx context.Context, in listGuestsArgs) (any, error) {
	if in.Type != "" && in.Type != "qemu" && in.Type != "lxc" {
		return nil, errors.New("type must be qemu or lxc")
	}
	if in.Status != "" && in.Status != "running" && in.Status != "stopped" {
		return nil, errors.New("status must be running or stopped")
	}
	if err := t.checkNode(ctx, in.Node); err != nil {
		return nil, err
	}
	rs, err := t.pve.Resources(ctx, "vm")
	if err != nil {
		return nil, err
	}
	out := []guestSummary{}
	for _, r := range rs {
		if (in.Node == "" || r.Node == in.Node) && (in.Type == "" || r.Type == in.Type) &&
			(in.Status == "" || r.Status == in.Status) && (in.Pool == "" || r.Pool == in.Pool) &&
			strings.Contains(strings.ToLower(r.Name), strings.ToLower(in.Name)) &&
			(in.Tag == "" || slices.Contains(split(r.Tags), in.Tag)) && (r.Template == 1) == in.Templates {
			out = append(out, summarize(r))
		}
	}
	slices.SortFunc(out, func(a, b guestSummary) int { return a.VMID - b.VMID })
	result := map[string]any{"count": len(out), "guests": out}
	if len(rs) == 0 {
		result["note"] = "Proxmox lists only what the API token may see. If there should be guests, check the token's permissions (VM.Audit)."
	}
	return result, nil
}

// checkNode returns an error that names the cluster's nodes when it has none called name.
// Without it, a filter on a misspelled node looks like an empty node.
func (t *tools) checkNode(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	rs, err := t.pve.Resources(ctx, "node")
	if err != nil {
		return err
	}
	var names []string
	for _, r := range rs {
		names = append(names, r.Node)
	}
	if slices.Contains(names, name) {
		return nil
	}
	slices.Sort(names)
	return fmt.Errorf("there is no node %q; the nodes are: %s", name, strings.Join(names, ", "))
}

func (t *tools) getGuest(ctx context.Context, in guestArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	var config any
	if err := t.pve.Get(ctx, r.Path()+"/config", nil, &config); err != nil {
		return nil, err
	}
	return map[string]any{"guest": summarize(r), "template": r.Template == 1, "config": redact(config)}, nil
}

func (t *tools) guestAddresses(ctx context.Context, in guestArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	if r.Status != "running" {
		return nil, fmt.Errorf("guest %d (%s) is %s, so it has no addresses", in.VMID, r.Name, r.Status)
	}
	type iface struct {
		Name      string   `json:"name"`
		MAC       string   `json:"mac,omitempty"`
		Addresses []string `json:"addresses"`
	}
	out := []iface{}
	if r.Type == "lxc" {
		var ifaces []struct {
			Name  string `json:"name"`
			MAC   string `json:"hwaddr"`
			Inet  string `json:"inet"`
			Inet6 string `json:"inet6"`
		}
		if err := t.pve.Get(ctx, r.Path()+"/interfaces", nil, &ifaces); err != nil {
			return nil, err
		}
		for _, i := range ifaces {
			if i.Name != "lo" {
				out = append(out, iface{i.Name, i.MAC, append([]string{}, split(i.Inet+","+i.Inet6)...)})
			}
		}
	} else {
		var agent struct {
			Result []struct {
				Name      string `json:"name"`
				MAC       string `json:"hardware-address"`
				Addresses []struct {
					Address string `json:"ip-address"`
					Prefix  int    `json:"prefix"`
				} `json:"ip-addresses"`
			} `json:"result"`
		}
		if err := t.pve.Get(ctx, r.Path()+"/agent/network-get-interfaces", nil, &agent); err != nil {
			var apiErr *proxmox.APIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
				return nil, fmt.Errorf("the API token may not ask the QEMU guest agent; it needs VM.GuestAgent.Audit on the VM, or VM.Monitor before Proxmox VE 9: %w", err)
			}
			return nil, fmt.Errorf("ask the QEMU guest agent, which must be installed in the VM and enabled in its options: %w", err)
		}
		for _, i := range agent.Result {
			if i.Name == "lo" {
				continue
			}
			n := iface{i.Name, i.MAC, []string{}}
			for _, a := range i.Addresses {
				n.Addresses = append(n.Addresses, a.Address+"/"+strconv.Itoa(a.Prefix))
			}
			out = append(out, n)
		}
	}
	return map[string]any{"vmid": in.VMID, "name": r.Name, "interfaces": out}, nil
}

func (t *tools) listSnapshots(ctx context.Context, in guestArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parent      string         `json:"parent"`
		Time        proxmox.Number `json:"snaptime"`
		VMState     proxmox.Number `json:"vmstate"`
	}
	if err := t.pve.Get(ctx, r.Path()+"/snapshot", nil, &entries); err != nil {
		return nil, err
	}
	type snapshot struct {
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Parent      string `json:"parent,omitempty"`
		Created     string `json:"created,omitempty"`
		Memory      bool   `json:"includes_memory"`
	}
	out := []snapshot{}
	for _, e := range entries {
		if e.Name != "current" { // the running state, not a snapshot
			out = append(out, snapshot{e.Name, strings.TrimSpace(e.Description), e.Parent, stamp(e.Time), e.VMState == 1})
		}
	}
	slices.SortStableFunc(out, func(a, b snapshot) int { return strings.Compare(a.Created, b.Created) })
	return map[string]any{"vmid": in.VMID, "name": r.Name, "snapshots": out}, nil
}

type listStorageArgs struct {
	Node string `json:"node,omitempty" jsonschema:"only storages of this node"`
}

func (t *tools) listStorage(ctx context.Context, in listStorageArgs) (any, error) {
	if err := t.checkNode(ctx, in.Node); err != nil {
		return nil, err
	}
	rs, err := t.pve.Resources(ctx, "storage")
	if err != nil {
		return nil, err
	}
	type storage struct {
		Storage     string   `json:"storage"`
		Node        string   `json:"node"`
		Type        string   `json:"type"`
		Status      string   `json:"status"`
		Shared      bool     `json:"shared"`
		Content     []string `json:"content"`
		UsedGiB     float64  `json:"used_gib"`
		SizeGiB     float64  `json:"size_gib"`
		UsedPercent float64  `json:"used_percent"`
	}
	out := []storage{}
	for _, r := range rs {
		if in.Node == "" || r.Node == in.Node {
			out = append(out, storage{r.Storage, r.Node, r.PluginType, r.Status, r.Shared == 1, split(r.Content),
				gib(r.Disk), gib(r.MaxDisk), share(r.Disk, r.MaxDisk)})
		}
	}
	slices.SortFunc(out, func(a, b storage) int { return strings.Compare(a.Node+"/"+a.Storage, b.Node+"/"+b.Storage) })
	return map[string]any{"storages": out}, nil
}

type listContentArgs struct {
	Node    string `json:"node" jsonschema:"node to ask; any node that has the storage"`
	Storage string `json:"storage" jsonschema:"storage name, from list_storage"`
	Content string `json:"content,omitempty" jsonschema:"only this kind: backup, iso, vztmpl, images, rootdir or import"`
	VMID    int    `json:"vmid,omitempty" jsonschema:"only volumes of this guest"`
	Limit   int    `json:"limit,omitempty" jsonschema:"most entries to return, 100 by default, 500 at most"`
}

func (t *tools) listStorageContent(ctx context.Context, in listContentArgs) (any, error) {
	if err := errors.Join(checkName("node", in.Node), checkName("storage", in.Storage)); err != nil {
		return nil, err
	}
	params := url.Values{}
	set(params, "content", in.Content)
	if in.VMID != 0 {
		params.Set("vmid", strconv.Itoa(in.VMID))
	}
	type entry struct {
		VolID     string         `json:"volid"`
		Content   string         `json:"content"`
		Format    string         `json:"format"`
		Size      proxmox.Number `json:"size"`
		Created   proxmox.Number `json:"ctime"`
		VMID      proxmox.Number `json:"vmid"`
		Notes     string         `json:"notes"`
		Protected proxmox.Number `json:"protected"`
	}
	var entries []entry
	if err := t.pve.Get(ctx, "/nodes/"+in.Node+"/storage/"+in.Storage+"/content", params, &entries); err != nil {
		return nil, err
	}
	type volume struct {
		VolID     string  `json:"volid"`
		Content   string  `json:"content"`
		Format    string  `json:"format,omitempty"`
		SizeGiB   float64 `json:"size_gib"`
		Created   string  `json:"created,omitempty"`
		VMID      int     `json:"vmid,omitempty"`
		Notes     string  `json:"notes,omitempty"`
		Protected bool    `json:"protected,omitempty"`
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return int(b.Created - a.Created) })
	out := []volume{}
	for _, e := range entries[:min(len(entries), orDefault(in.Limit, 100, 500))] {
		out = append(out, volume{e.VolID, e.Content, e.Format, gib(e.Size), stamp(e.Created), int(e.VMID), e.Notes, e.Protected == 1})
	}
	result := map[string]any{"total": len(entries), "volumes": out}
	if len(entries) == 0 {
		result["note"] = "Proxmox leaves out what the API token may not see. Listing backups needs VM.Backup on the guest and Datastore.AllocateSpace on the storage; listing guest disks needs VM.Config.Disk."
	}
	return result, nil
}

func (t *tools) listBackupJobs(ctx context.Context, _ noArgs) (any, error) {
	var jobs any
	if err := t.pve.Get(ctx, "/cluster/backup", nil, &jobs); err != nil {
		return nil, err
	}
	var uncovered []struct {
		VMID proxmox.Number `json:"vmid"`
		Name string         `json:"name"`
		Type string         `json:"type"`
	}
	if err := t.pve.Get(ctx, "/cluster/backup-info/not-backed-up", nil, &uncovered); err != nil {
		return nil, err
	}
	type guest struct {
		VMID int    `json:"vmid"`
		Name string `json:"name"`
		Type string `json:"type"`
	}
	out := []guest{}
	for _, g := range uncovered {
		out = append(out, guest{int(g.VMID), g.Name, g.Type})
	}
	return bounded(map[string]any{"jobs": redact(jobs), "guests_without_job": out})
}

type listTasksArgs struct {
	Node       string `json:"node,omitempty" jsonschema:"read this node's full task history; without it, only the cluster's recent tasks are searched"`
	VMID       int    `json:"vmid,omitempty" jsonschema:"only tasks of this guest"`
	ErrorsOnly bool   `json:"errors_only,omitempty" jsonschema:"only tasks that failed"`
	Limit      int    `json:"limit,omitempty" jsonschema:"most tasks to return, 25 by default, 200 at most"`
}

func (t *tools) listTasks(ctx context.Context, in listTasksArgs) (any, error) {
	limit := orDefault(in.Limit, 25, 200)
	path, params := "/cluster/tasks", url.Values{}
	if in.Node != "" {
		if err := checkName("node", in.Node); err != nil {
			return nil, err
		}
		path = "/nodes/" + in.Node + "/tasks"
		params = url.Values{"limit": {strconv.Itoa(limit)}, "source": {"all"}}
		if in.ErrorsOnly {
			params.Set("errors", "1")
		}
		if in.VMID != 0 {
			params.Set("vmid", strconv.Itoa(in.VMID))
		}
	}
	type entry struct {
		UPID   string         `json:"upid"`
		Node   string         `json:"node"`
		Type   string         `json:"type"`
		ID     string         `json:"id"`
		User   string         `json:"user"`
		Start  proxmox.Number `json:"starttime"`
		End    proxmox.Number `json:"endtime"`
		Status string         `json:"status"`
	}
	var entries []entry
	if err := t.pve.Get(ctx, path, params, &entries); err != nil {
		return nil, err
	}
	type task struct {
		Task    string `json:"task"`
		Node    string `json:"node"`
		Type    string `json:"type"`
		ID      string `json:"id,omitempty"`
		User    string `json:"user"`
		Started string `json:"started"`
		Ended   string `json:"ended,omitempty"`
		Result  string `json:"result"`
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return int(b.Start - a.Start) })
	out := []task{}
	for _, e := range entries {
		running := e.End == 0
		failed := !running && e.Status != "OK" && !strings.HasPrefix(e.Status, "WARNINGS")
		if (in.VMID != 0 && e.ID != strconv.Itoa(in.VMID)) || (in.ErrorsOnly && !failed) || len(out) == limit {
			continue
		}
		if running {
			e.Status = "running"
		}
		out = append(out, task{e.UPID, e.Node, e.Type, e.ID, e.User, stamp(e.Start), stamp(e.End), e.Status})
	}
	result := map[string]any{"tasks": out}
	if len(out) == 0 && in.Node == "" {
		result["note"] = "This searches only the cluster's recent tasks. Give a node to search its full history."
	}
	return result, nil
}

type getTaskArgs struct {
	Task  string `json:"task" jsonschema:"task ID (UPID:...), from list_tasks or a tool that started a task"`
	Lines int    `json:"lines,omitempty" jsonschema:"how many lines from the end of the log, 50 by default, 500 at most"`
}

func (t *tools) getTask(ctx context.Context, in getTaskArgs) (any, error) {
	ts, err := t.pve.TaskStatus(ctx, in.Task)
	if err != nil {
		return nil, err
	}
	log, err := t.pve.TaskLog(ctx, in.Task, orDefault(in.Lines, 50, 500))
	if err != nil {
		return nil, err
	}
	r := newTaskResult(in.Task, ts)
	return bounded(map[string]any{
		"task": r.Task, "state": r.State, "result": r.Result, "type": ts.Type, "id": ts.ID, "node": ts.Node,
		"user": ts.User, "started": stamp(ts.StartTime), "log": log,
	})
}

type getMetricsArgs struct {
	Node      string `json:"node,omitempty" jsonschema:"name of a node"`
	VMID      int    `json:"vmid,omitempty" jsonschema:"ID of a guest"`
	Timeframe string `json:"timeframe,omitempty" jsonschema:"hour (default), day, week, month or year"`
}

type series struct {
	Average float64 `json:"average"`
	Maximum float64 `json:"maximum"`
	Latest  float64 `json:"latest"`
	sum     float64
	n       int
}

func (t *tools) getMetrics(ctx context.Context, in getMetricsArgs) (any, error) {
	if (in.Node == "") == (in.VMID == 0) {
		return nil, errors.New("give either node or vmid")
	}
	if in.Timeframe == "" {
		in.Timeframe = "hour"
	}
	path, subject := "/nodes/"+in.Node, in.Node
	if in.VMID != 0 {
		r, err := t.pve.Guest(ctx, in.VMID)
		if err != nil {
			return nil, err
		}
		path, subject = r.Path(), fmt.Sprintf("%d (%s)", in.VMID, r.Name)
	} else if err := checkName("node", in.Node); err != nil {
		return nil, err
	}
	var points []map[string]any
	if err := t.pve.Get(ctx, path+"/rrddata", url.Values{"timeframe": {in.Timeframe}, "cf": {"AVERAGE"}}, &points); err != nil {
		return nil, err
	}
	metrics := map[string]*series{}
	for _, p := range points {
		for k, v := range p {
			f, ok := v.(float64)
			if !ok || k == "time" {
				continue
			}
			s := metrics[k]
			if s == nil {
				s = &series{Maximum: math.Inf(-1)}
				metrics[k] = s
			}
			s.sum, s.n, s.Maximum, s.Latest = s.sum+f, s.n+1, max(s.Maximum, f), f
		}
	}
	for _, s := range metrics {
		s.Average, s.Maximum, s.Latest = tidy(s.sum/float64(s.n)), tidy(s.Maximum), tidy(s.Latest)
	}
	return map[string]any{"subject": subject, "timeframe": in.Timeframe, "samples": len(points), "metrics": metrics}, nil
}

// tidy drops decimals that say nothing: whole numbers for bytes, four places for fractions.
func tidy(f float64) float64 {
	if math.Abs(f) >= 100 {
		return math.Round(f)
	}
	return math.Round(f*10000) / 10000
}
