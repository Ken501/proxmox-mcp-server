# Tools

A tool exists only if the server's [mode](../configuration.md#modes) allows it.

## Reading

| Tool | Shows |
| --- | --- |
| `get_cluster_status` | Quorum, version, and which nodes are online |
| `get_ceph_status` | Ceph's health, capacity and activity, and each OSD's latency |
| `list_nodes` | Nodes with uptime, CPU, memory and disk use |
| `list_guests` | VMs and containers, filtered by node, type, status, name, tag or pool |
| `get_guest` | A guest's status and whole configuration |
| `get_guest_addresses` | A running guest's IP addresses |
| `list_snapshots` | A guest's snapshots |
| `list_storage` | Storages and their free space |
| `list_storage_content` | Backups, ISO images, templates and disks on a storage |
| `list_backup_jobs` | Backup jobs, and the guests none of them covers |
| `list_tasks` | Recent tasks, or only the failed ones |
| `get_task` | A task's state and log |
| `get_metrics` | A node's or guest's use over an hour, day, week, month or year |

## From `operate` mode

| Tool | Does |
| --- | --- |
| `start_guest`, `shutdown_guest`, `reboot_guest` | Power, the clean way |
| `stop_guest` | Cuts the power. Needs confirmation |
| `create_snapshot` | Takes a snapshot, with a VM's memory if you want |
| `create_backup` | Backs a guest up to a storage |

## From `manage` mode

| Tool | Does |
| --- | --- |
| `clone_guest` | Copies a guest or template, with the next free ID unless you give one |
| `update_guest` | Changes cores, memory, name, notes, tags or start at boot |
| `resize_disk` | Grows a disk |
| `migrate_guest` | Moves a guest to another node, live if it is a running VM |
| `rollback_snapshot`, `delete_snapshot` | Need confirmation |
| `delete_guest` | Deletes a stopped guest and its disks. Needs confirmation |
| `upload_file` | Uploads a file, if an [upload directory](../configuration.md#what-the-server-may-do) is set |

## The whole API

| Tool | Does |
| --- | --- |
| `find_api_calls` | Searches all calls the mode allows |
| `describe_api_call` | Shows a call's parameters and the permissions it needs |
| `api_read` | Makes any `GET` call |
| `api_write` | Makes any `POST` or `PUT` call. From `operate` mode |
| `api_delete` | Makes any `DELETE` call. From `manage` mode |

The [API reference](api-calls.md) lists every call. The server checks parameters before it
sends them, so most mistakes never reach Proxmox.

## Confirming dangerous calls

Calls that can interrupt a service or lose data have a `confirm` parameter. The assistant must
put there

- the **exact name** of the guest, for calls on a guest. The server compares it with the name
  Proxmox has for that ID, so a wrong ID stops there;
- the last value in the path otherwise, for example the pool's name for
  `DELETE /pools/{poolid}`. If the path has no value, its last word.

It catches mix-ups. It doesn't ask *you*: your client does that, if you let it ask before
running a tool.

## Tasks

Most changes start a task in Proxmox. The tools wait up to 30 seconds for it and return its
result, or the end of its log if it failed. For longer tasks they return the task's ID, which
`get_task` follows. `wait_seconds` changes the wait, up to 300.
