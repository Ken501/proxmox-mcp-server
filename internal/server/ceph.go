package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Ken501/proxmox-mcp-server/internal/proxmox"
)

type cephCheck struct {
	Name     string   `json:"name"`
	Severity string   `json:"severity"`
	Message  string   `json:"message"`
	Muted    bool     `json:"muted,omitempty"`
	Details  []string `json:"details,omitempty"`
}

type cephOSD struct {
	Name            string         `json:"name"`
	Host            string         `json:"host"`
	Status          string         `json:"status"`
	In              bool           `json:"in"`
	Class           string         `json:"class,omitempty"`
	UsedPercent     float64        `json:"used_percent"`
	CommitLatencyMS proxmox.Number `json:"commit_latency_ms"`
}

// osdNode is an entry of the tree Proxmox lists OSDs in: a root, a host or an OSD.
type osdNode struct {
	Type     string         `json:"type"`
	Name     string         `json:"name"`
	Host     string         `json:"host"`
	Status   string         `json:"status"`
	In       proxmox.Number `json:"in"`
	Class    string         `json:"device_class"`
	Percent  proxmox.Number `json:"percent_used"`
	Latency  proxmox.Number `json:"commit_latency_ms"`
	Children []osdNode      `json:"children"`
}

func (n osdNode) osds() []cephOSD {
	if n.Type == "osd" {
		return []cephOSD{{n.Name, n.Host, n.Status, n.In == 1, n.Class, round(float64(n.Percent)), n.Latency}}
	}
	var out []cephOSD
	for _, c := range n.Children {
		out = append(out, c.osds()...)
	}
	return out
}

func (t *tools) cephStatus(ctx context.Context, _ noArgs) (any, error) {
	var status struct {
		Health struct {
			Status string `json:"status"`
			Checks map[string]struct {
				Severity string `json:"severity"`
				Muted    bool   `json:"muted"`
				Summary  struct {
					Message string `json:"message"`
				} `json:"summary"`
				Detail []struct {
					Message string `json:"message"`
				} `json:"detail"`
			} `json:"checks"`
		} `json:"health"`
		PGMap struct {
			Used     proxmox.Number `json:"bytes_used"`
			Total    proxmox.Number `json:"bytes_total"`
			Read     proxmox.Number `json:"read_bytes_sec"`
			Write    proxmox.Number `json:"write_bytes_sec"`
			Recovery proxmox.Number `json:"recovering_bytes_per_sec"`
			States   []struct {
				Name  string         `json:"state_name"`
				Count proxmox.Number `json:"count"`
			} `json:"pgs_by_state"`
		} `json:"pgmap"`
	}
	if err := t.pve.Get(ctx, "/cluster/ceph/status", nil, &status); err != nil {
		return nil, err
	}
	checks := []cephCheck{}
	for name, c := range status.Health.Checks {
		check := cephCheck{Name: name, Severity: c.Severity, Message: c.Summary.Message, Muted: c.Muted}
		for _, d := range c.Detail[:min(len(c.Detail), 10)] {
			check.Details = append(check.Details, strings.TrimSpace(d.Message))
		}
		checks = append(checks, check)
	}
	slices.SortFunc(checks, func(a, b cephCheck) int { return strings.Compare(a.Name, b.Name) })
	pgs := map[string]proxmox.Number{}
	for _, s := range status.PGMap.States {
		pgs[s.Name] = s.Count
	}
	out := map[string]any{
		"health": status.Health.Status, "checks": checks, "placement_groups": pgs,
		"used_gib": gib(status.PGMap.Used), "size_gib": gib(status.PGMap.Total), "used_percent": share(status.PGMap.Used, status.PGMap.Total),
		"read_bytes_per_second": status.PGMap.Read, "write_bytes_per_second": status.PGMap.Write, "recovery_bytes_per_second": status.PGMap.Recovery,
	}
	osds, err := t.cephOSDs(ctx)
	if err != nil {
		out["note"] = "The OSDs couldn't be listed: " + err.Error()
		return out, nil
	}
	out["osds"] = osds
	return out, nil
}

// cephOSDs asks the online nodes for the OSDs until one that runs Ceph answers.
func (t *tools) cephOSDs(ctx context.Context) ([]cephOSD, error) {
	nodes, err := t.pve.Resources(ctx, "node")
	if err != nil {
		return nil, err
	}
	err = errors.New("no node is online")
	for _, n := range nodes {
		if n.Status != "online" {
			continue
		}
		var tree struct {
			Root osdNode `json:"root"`
		}
		if err = t.pve.Get(ctx, "/nodes/"+n.Node+"/ceph/osd", nil, &tree); err != nil {
			continue
		}
		osds := tree.Root.osds()
		slices.SortFunc(osds, func(a, b cephOSD) int {
			return cmp.Or(cmp.Compare(b.CommitLatencyMS, a.CommitLatencyMS), strings.Compare(a.Name, b.Name))
		})
		return osds, nil
	}
	return nil, err
}
