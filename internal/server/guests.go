package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/Ken501/proxmox-mcp-server/internal/api"
	"github.com/Ken501/proxmox-mcp-server/internal/proxmox"
)

// waited is part of the arguments of every tool that starts a task.
type waited struct {
	Wait *int `json:"wait_seconds,omitempty" jsonschema:"how long to wait for the task, 30 by default, 300 at most, 0 to not wait"`
}

func (t *tools) addGuests() {
	add(t, api.Operate, changes, "start_guest", "Start a guest", "Starts a VM or container.", t.startGuest)
	add(t, api.Operate, disrupts, "shutdown_guest", "Shut down a guest",
		"Shuts a VM or container down cleanly, by asking its operating system.", t.shutdownGuest)
	add(t, api.Operate, disrupts, "reboot_guest", "Reboot a guest",
		"Reboots a VM or container cleanly. Pending configuration changes take effect.", t.rebootGuest)
	add(t, api.Operate, disrupts, "stop_guest", "Force a guest off",
		"Cuts the power of a VM or container. Unsaved data is lost; prefer shutdown_guest. Ask the user first.", t.stopGuest)
	add(t, api.Operate, changes, "create_snapshot", "Create a snapshot",
		"Takes a snapshot of a guest. A snapshot is not a backup: it is stored with the guest's disks.", t.createSnapshot)
	add(t, api.Operate, changes, "create_backup", "Back up a guest",
		"Backs up a guest to a storage. Backups can take long; follow the task with get_task.", t.createBackup)

	add(t, api.Manage, changes, "clone_guest", "Clone a guest",
		"Creates a new guest as a copy of a guest or template. Without new_vmid, the next free ID is used.", t.cloneGuest)
	add(t, api.Manage, changes, "update_guest", "Change a guest's resources",
		"Changes a guest's CPU cores, memory, name, description, tags or start at boot. Only the given values change. A running VM may need a reboot to use them. For other settings, use api_write with PUT /nodes/{node}/qemu/{vmid}/config.", t.updateGuest)
	add(t, api.Manage, changes, "resize_disk", "Grow a disk",
		"Grows a guest's disk. Disks can't be shrunk. The partition and file system inside a VM must be grown separately.", t.resizeDisk)
	add(t, api.Manage, disrupts, "migrate_guest", "Migrate a guest",
		"Moves a guest to another node. A running VM moves live; a running container is restarted on the target.", t.migrateGuest)
	add(t, api.Manage, disrupts, "rollback_snapshot", "Roll back to a snapshot",
		"Returns a guest to a snapshot. Everything written since is lost. Ask the user first.", t.rollbackSnapshot)
	add(t, api.Manage, disrupts, "delete_snapshot", "Delete a snapshot",
		"Deletes a guest's snapshot. Ask the user first.", t.deleteSnapshot)
	add(t, api.Manage, disrupts, "delete_guest", "Delete a guest",
		"Permanently deletes a stopped VM or container with its disks. Ask the user first.", t.deleteGuest)
}

// run sends a change to a guest and waits for its task.
func (t *tools) run(ctx context.Context, method, path string, params url.Values, w waited) (any, error) {
	shown := map[string]any{}
	for k := range params {
		shown[k] = params.Get(k)
	}
	t.logChange(method, path, shown)
	var data any
	if err := t.pve.Do(ctx, method, path, params, &data); err != nil {
		return nil, err
	}
	if s, ok := data.(string); ok && proxmox.IsTask(s) {
		return t.wait(ctx, s, w.Wait)
	}
	return map[string]any{"done": true}, nil
}

func (t *tools) power(ctx context.Context, vmid int, action string, params url.Values, w waited) (any, error) {
	r, err := t.pve.Guest(ctx, vmid)
	if err != nil {
		return nil, err
	}
	return t.run(ctx, "POST", r.Path()+"/status/"+action, params, w)
}

type powerArgs struct {
	guestArgs
	waited
}

func (t *tools) startGuest(ctx context.Context, in powerArgs) (any, error) {
	return t.power(ctx, in.VMID, "start", nil, in.waited)
}

type shutdownArgs struct {
	powerArgs
	Timeout int `json:"timeout,omitempty" jsonschema:"seconds Proxmox gives the guest to shut down"`
}

func (a shutdownArgs) params() url.Values {
	if a.Timeout <= 0 {
		return nil
	}
	return url.Values{"timeout": {strconv.Itoa(a.Timeout)}}
}

func (t *tools) shutdownGuest(ctx context.Context, in shutdownArgs) (any, error) {
	return t.power(ctx, in.VMID, "shutdown", in.params(), in.waited)
}

func (t *tools) rebootGuest(ctx context.Context, in shutdownArgs) (any, error) {
	return t.power(ctx, in.VMID, "reboot", in.params(), in.waited)
}

type confirmed struct {
	Confirm string `json:"confirm" jsonschema:"the guest's exact name, to make sure it is the right one"`
}

type stopArgs struct {
	powerArgs
	confirmed
}

// confirmedGuest finds a guest and checks that the caller named it.
func (t *tools) confirmedGuest(ctx context.Context, vmid int, c confirmed) (proxmox.Resource, error) {
	r, err := t.pve.Guest(ctx, vmid)
	if err != nil {
		return r, err
	}
	return r, confirmGuest(r, c.Confirm)
}

func (t *tools) stopGuest(ctx context.Context, in stopArgs) (any, error) {
	r, err := t.confirmedGuest(ctx, in.VMID, in.confirmed)
	if err != nil {
		return nil, err
	}
	return t.run(ctx, "POST", r.Path()+"/status/stop", nil, in.waited)
}

type createSnapshotArgs struct {
	guestArgs
	Snapshot    string `json:"snapshot" jsonschema:"name of the new snapshot: a letter first, then letters, digits, - and _"`
	Description string `json:"description,omitempty" jsonschema:"why the snapshot was taken"`
	Memory      bool   `json:"include_memory,omitempty" jsonschema:"also save a running VM's memory; VMs only"`
	waited
}

func (t *tools) createSnapshot(ctx context.Context, in createSnapshotArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	params := url.Values{"snapname": {in.Snapshot}}
	set(params, "description", in.Description)
	if in.Memory {
		if r.Type != "qemu" {
			return nil, errors.New("include_memory works only for VMs")
		}
		params.Set("vmstate", "1")
	}
	return t.run(ctx, "POST", r.Path()+"/snapshot", params, in.waited)
}

type createBackupArgs struct {
	guestArgs
	Storage string `json:"storage" jsonschema:"storage that accepts backups, from list_storage"`
	Mode    string `json:"mode,omitempty" jsonschema:"snapshot (default, the guest keeps running), suspend or stop"`
	Notes   string `json:"notes,omitempty" jsonschema:"notes to store with the backup"`
	waited
}

func (t *tools) createBackup(ctx context.Context, in createBackupArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	params := url.Values{"vmid": {strconv.Itoa(in.VMID)}, "storage": {in.Storage}, "mode": {"snapshot"}, "compress": {"zstd"}}
	set(params, "mode", in.Mode)
	set(params, "notes-template", in.Notes)
	return t.run(ctx, "POST", "/nodes/"+url.PathEscape(r.Node)+"/vzdump", params, in.waited)
}

type cloneArgs struct {
	guestArgs
	Name    string `json:"name" jsonschema:"name of the new guest; it must be a valid host name"`
	NewVMID int    `json:"new_vmid,omitempty" jsonschema:"ID of the new guest"`
	Node    string `json:"node,omitempty" jsonschema:"node to put the clone on; needs shared storage"`
	Storage string `json:"storage,omitempty" jsonschema:"storage for a full clone's disks"`
	Pool    string `json:"pool,omitempty" jsonschema:"resource pool to add the clone to"`
	Linked  bool   `json:"linked,omitempty" jsonschema:"make a linked clone, which is fast but depends on its template; the source must be a template"`
	waited
}

func (t *tools) cloneGuest(ctx context.Context, in cloneArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	if in.NewVMID == 0 {
		var next proxmox.Number
		if err := t.pve.Get(ctx, "/cluster/nextid", nil, &next); err != nil {
			return nil, err
		}
		in.NewVMID = int(next)
	}
	params := url.Values{"newid": {strconv.Itoa(in.NewVMID)}, "full": {"1"}}
	if r.Type == "lxc" {
		params.Set("hostname", in.Name)
	} else {
		params.Set("name", in.Name)
	}
	if in.Linked {
		params.Set("full", "0")
	}
	set(params, "target", in.Node)
	set(params, "storage", in.Storage)
	set(params, "pool", in.Pool)
	task, err := t.run(ctx, "POST", r.Path()+"/clone", params, in.waited)
	if err != nil {
		return nil, err
	}
	return map[string]any{"new_vmid": in.NewVMID, "clone": task}, nil
}

type updateArgs struct {
	guestArgs
	Cores       int     `json:"cores,omitempty" jsonschema:"CPU cores; for VMs, cores per socket"`
	MemoryMiB   int     `json:"memory_mib,omitempty" jsonschema:"memory in MiB"`
	Name        string  `json:"name,omitempty" jsonschema:"new name; it must be a valid host name"`
	Description *string `json:"description,omitempty" jsonschema:"new notes; an empty text removes them"`
	Tags        *string `json:"tags,omitempty" jsonschema:"all tags, separated by semicolons; an empty text removes them"`
	OnBoot      *bool   `json:"start_at_boot,omitempty" jsonschema:"start the guest when its node starts"`
}

func (t *tools) updateGuest(ctx context.Context, in updateArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	if in.Cores > 0 {
		params.Set("cores", strconv.Itoa(in.Cores))
	}
	if in.MemoryMiB > 0 {
		params.Set("memory", strconv.Itoa(in.MemoryMiB))
	}
	if r.Type == "lxc" {
		set(params, "hostname", in.Name)
	} else {
		set(params, "name", in.Name)
	}
	if in.Description != nil {
		params.Set("description", *in.Description)
	}
	if in.Tags != nil {
		params.Set("tags", *in.Tags)
	}
	if in.OnBoot != nil {
		params.Set("onboot", map[bool]string{true: "1", false: "0"}[*in.OnBoot])
	}
	if len(params) == 0 {
		return nil, errors.New("give at least one value to change")
	}
	if _, err := t.run(ctx, "PUT", r.Path()+"/config", params, waited{}); err != nil {
		return nil, err
	}
	var pending []struct {
		Key     string `json:"key"`
		Pending any    `json:"pending"`
	}
	out := map[string]any{"done": true}
	if err := t.pve.Get(ctx, r.Path()+"/pending", nil, &pending); err == nil {
		var keys []string
		for _, p := range pending {
			if p.Pending != nil {
				keys = append(keys, p.Key)
			}
		}
		if len(keys) > 0 {
			out["pending_until_reboot"] = keys
		}
	}
	return out, nil
}

type resizeArgs struct {
	guestArgs
	Disk string `json:"disk" jsonschema:"disk to grow, for example scsi0 or rootfs, from get_guest"`
	Size string `json:"size" jsonschema:"new size such as 40G, or +10G to add to the current size"`
	waited
}

func (t *tools) resizeDisk(ctx context.Context, in resizeArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	return t.run(ctx, "PUT", r.Path()+"/resize", url.Values{"disk": {in.Disk}, "size": {in.Size}}, in.waited)
}

type migrateArgs struct {
	guestArgs
	Target     string `json:"target" jsonschema:"node to move the guest to"`
	LocalDisks bool   `json:"with_local_disks,omitempty" jsonschema:"also move disks on local storage; VMs only"`
	waited
}

func (t *tools) migrateGuest(ctx context.Context, in migrateArgs) (any, error) {
	r, err := t.pve.Guest(ctx, in.VMID)
	if err != nil {
		return nil, err
	}
	if in.Target == r.Node {
		return nil, fmt.Errorf("guest %d is already on %s", in.VMID, r.Node)
	}
	params := url.Values{"target": {in.Target}}
	if r.Status == "running" {
		if r.Type == "lxc" {
			params.Set("restart", "1")
		} else {
			params.Set("online", "1")
		}
	}
	if in.LocalDisks && r.Type == "qemu" {
		params.Set("with-local-disks", "1")
	}
	return t.run(ctx, "POST", r.Path()+"/migrate", params, in.waited)
}

type snapshotArgs struct {
	guestArgs
	Snapshot string `json:"snapshot" jsonschema:"name of the snapshot, from list_snapshots"`
	confirmed
	waited
}

func (t *tools) snapshotPath(ctx context.Context, in snapshotArgs) (string, error) {
	if err := checkName("snapshot", in.Snapshot); err != nil {
		return "", err
	}
	r, err := t.confirmedGuest(ctx, in.VMID, in.confirmed)
	return r.Path() + "/snapshot/" + in.Snapshot, err
}

func (t *tools) rollbackSnapshot(ctx context.Context, in snapshotArgs) (any, error) {
	path, err := t.snapshotPath(ctx, in)
	if err != nil {
		return nil, err
	}
	return t.run(ctx, "POST", path+"/rollback", nil, in.waited)
}

func (t *tools) deleteSnapshot(ctx context.Context, in snapshotArgs) (any, error) {
	path, err := t.snapshotPath(ctx, in)
	if err != nil {
		return nil, err
	}
	return t.run(ctx, "DELETE", path, nil, in.waited)
}

type deleteArgs struct {
	guestArgs
	Purge bool `json:"purge,omitempty" jsonschema:"also remove the guest from backup, replication and high-availability jobs"`
	confirmed
	waited
}

func (t *tools) deleteGuest(ctx context.Context, in deleteArgs) (any, error) {
	r, err := t.confirmedGuest(ctx, in.VMID, in.confirmed)
	if err != nil {
		return nil, err
	}
	if r.Status == "running" {
		return nil, fmt.Errorf("guest %d (%s) is running; shut it down first", in.VMID, r.Name)
	}
	params := url.Values{}
	if in.Purge {
		params.Set("purge", "1")
	}
	return t.run(ctx, "DELETE", r.Path(), params, in.waited)
}

// set sets a parameter unless value is empty.
func set(params url.Values, key, value string) {
	if value != "" {
		params.Set(key, value)
	}
}
