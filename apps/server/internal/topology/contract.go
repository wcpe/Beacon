// Package topology defines the declarative Beacon topology contract.
//
// The contract describes desired routing topology only. Runtime endpoints,
// heartbeats, health, leases and credentials are intentionally not part of
// this document. Those facts are owned by Beacon's runtime registration path.
package topology

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	APIVersion = "beacon.wcpe.dev/v1alpha1"
	Kind       = "BeaconTopology"
)

var codePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// Manifest is the complete desired topology document.
type Manifest struct {
	APIVersion string   `yaml:"apiVersion" json:"apiVersion"`
	Kind       string   `yaml:"kind" json:"kind"`
	Metadata   Metadata `yaml:"metadata" json:"metadata"`
	Spec       Spec     `yaml:"spec" json:"spec"`
}

type Metadata struct {
	Name        string `yaml:"name" json:"name"`
	Namespace   string `yaml:"namespace" json:"namespace"`
	Environment string `yaml:"environment" json:"environment"`
}

type Spec struct {
	Source     Source          `yaml:"source" json:"source"`
	Physical   Physical        `yaml:"physical" json:"physical"`
	Virtual    Virtual         `yaml:"virtual" json:"virtual"`
	Pools      map[string]Pool `yaml:"pools" json:"pools"`
	Servers    []Server        `yaml:"servers" json:"servers"`
	Routes     []Route         `yaml:"routes" json:"routes"`
	Allocation Allocation      `yaml:"allocation" json:"allocation"`
}

type Source struct {
	Type       string `yaml:"type" json:"type"`
	Repository string `yaml:"repository" json:"repository"`
	Path       string `yaml:"path" json:"path"`
}

type Physical struct {
	Clusters []Cluster `yaml:"clusters" json:"clusters"`
}

type Cluster struct {
	Code    string   `yaml:"code" json:"code"`
	Kind    string   `yaml:"kind" json:"kind"`
	Proxies []string `yaml:"proxies" json:"proxies"`
	Regions []Region `yaml:"regions" json:"regions"`
}

type Region struct {
	Code  string `yaml:"code" json:"code"`
	Zones []Zone `yaml:"zones" json:"zones"`
}

type Zone struct {
	Code     string `yaml:"code" json:"code"`
	StableID string `yaml:"stableId" json:"stableId"`
}

type Virtual struct {
	RouteGroups []RouteGroup `yaml:"routeGroups" json:"routeGroups"`
}

type RouteGroup struct {
	Code     string   `yaml:"code" json:"code"`
	ZoneRefs []string `yaml:"zoneRefs" json:"zoneRefs"`
}

type Pool struct {
	Members []string `yaml:"members" json:"members"`
}

type Server struct {
	ServerID       string            `yaml:"serverId" json:"serverId"`
	InstanceRef    string            `yaml:"instanceRef" json:"instanceRef"`
	Kind           string            `yaml:"kind" json:"kind"`
	ServiceRole    string            `yaml:"serviceRole" json:"serviceRole"`
	AgentRole      string            `yaml:"agentRole" json:"agentRole"`
	ClusterRef     string            `yaml:"clusterRef" json:"clusterRef"`
	ZoneRef        string            `yaml:"zoneRef" json:"zoneRef"`
	PoolRefs       []string          `yaml:"poolRefs" json:"poolRefs"`
	RouteGroupRefs []string          `yaml:"routeGroupRefs" json:"routeGroupRefs"`
	IsDefaultEntry bool              `yaml:"isDefaultEntry" json:"isDefaultEntry"`
	DesiredState   string            `yaml:"desiredState" json:"desiredState"`
	Tags           map[string]string `yaml:"tags" json:"tags"`
}

type Route struct {
	Code          string   `yaml:"code" json:"code"`
	ProxyRefs     []string `yaml:"proxyRefs" json:"proxyRefs"`
	TargetPool    string   `yaml:"targetPool" json:"targetPool"`
	FallbackPools []string `yaml:"fallbackPools" json:"fallbackPools"`
}

type Allocation struct {
	Strategy       string `yaml:"strategy" json:"strategy"`
	RequireHealthy bool   `yaml:"requireHealthy" json:"requireHealthy"`
	AllowDraining  bool   `yaml:"allowDraining" json:"allowDraining"`
}

// ParseYAML decodes a topology document and rejects unknown fields. Rejecting
// unknown fields is intentional because endpoint/token/runtime fields must not
// silently enter the GitOps contract.
func ParseYAML(data []byte) (Manifest, error) {
	var manifest Manifest
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode topology: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return Manifest{}, errors.New("decode topology: multiple YAML documents are not allowed")
		}
		return Manifest{}, fmt.Errorf("decode topology: %w", err)
	}
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// CanonicalDigest returns the SHA-256 digest of the JSON representation of
// the validated manifest. encoding/json sorts map keys, so equivalent map key
// order in YAML produces the same digest. The digest is suitable for release
// idempotency and Beacon apply CAS checks.
func (m Manifest) CanonicalDigest() (string, error) {
	if err := m.Validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("marshal canonical topology: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// Validate checks identity, references and routing invariants. It does not
// contact Beacon or JianManager and therefore remains suitable for GitOps
// preview and CI validation.
func (m Manifest) Validate() error {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	code := func(field, value string) {
		if value == "" {
			add("%s is required", field)
			return
		}
		if len(value) > 64 {
			add("%s exceeds 64 bytes", field)
		}
		if !codePattern.MatchString(value) {
			add("%s %q must match %s", field, value, codePattern.String())
		}
	}

	if m.APIVersion != APIVersion {
		add("apiVersion must be %q", APIVersion)
	}
	if m.Kind != Kind {
		add("kind must be %q", Kind)
	}
	code("metadata.name", m.Metadata.Name)
	code("metadata.namespace", m.Metadata.Namespace)
	code("metadata.environment", m.Metadata.Environment)
	if m.Metadata.Namespace != "" && m.Metadata.Environment != "" && m.Metadata.Namespace != m.Metadata.Environment {
		add("metadata.namespace %q must equal metadata.environment %q", m.Metadata.Namespace, m.Metadata.Environment)
	}
	if m.Spec.Source.Type != "" && m.Spec.Source.Type != "gitops" {
		add("spec.source.type must be gitops when provided")
	}
	if len(m.Spec.Physical.Clusters) == 0 {
		add("spec.physical.clusters must contain at least one cluster")
	}

	clusters := map[string]Cluster{}
	regions := map[string]struct{}{}
	zones := map[string]struct{}{}
	zoneCodes := map[string]string{}
	stableZones := map[string]string{}
	proxyRefs := map[string]string{}
	for ci, cluster := range m.Spec.Physical.Clusters {
		code(fmt.Sprintf("spec.physical.clusters[%d].code", ci), cluster.Code)
		if _, ok := clusters[cluster.Code]; ok && cluster.Code != "" {
			add("duplicate cluster code %q", cluster.Code)
		}
		clusters[cluster.Code] = cluster
		if cluster.Kind != "" && cluster.Kind != "proxy" && cluster.Kind != "mixed" {
			add("cluster %q kind must be proxy or mixed", cluster.Code)
		}
		for pi, proxy := range cluster.Proxies {
			code(fmt.Sprintf("cluster %q proxies[%d]", cluster.Code, pi), proxy)
			if prior, ok := proxyRefs[proxy]; ok {
				add("proxy %q is referenced by clusters %q and %q", proxy, prior, cluster.Code)
			} else if proxy != "" {
				proxyRefs[proxy] = cluster.Code
			}
		}
		for ri, region := range cluster.Regions {
			code(fmt.Sprintf("cluster %q regions[%d].code", cluster.Code, ri), region.Code)
			regionKey := cluster.Code + "/" + region.Code
			if _, ok := regions[regionKey]; ok && region.Code != "" {
				add("duplicate region code %q in cluster %q", region.Code, cluster.Code)
			}
			regions[regionKey] = struct{}{}
			for zi, zone := range region.Zones {
				code(fmt.Sprintf("region %q zones[%d].code", regionKey, zi), zone.Code)
				code(fmt.Sprintf("region %q zones[%d].stableId", regionKey, zi), zone.StableID)
				zoneKey := cluster.Code + "/" + region.Code + "/" + zone.Code
				if prior, ok := zoneCodes[zone.Code]; ok && zone.Code != "" {
					add("zone code %q is used by regions %q and %q; zoneRef must be globally unambiguous", zone.Code, prior, regionKey)
				} else if zone.Code != "" {
					zoneCodes[zone.Code] = regionKey
				}
				if _, ok := zones[zoneKey]; ok && zone.Code != "" {
					add("duplicate zone code %q in region %q", zone.Code, regionKey)
				}
				zones[zoneKey] = struct{}{}
				if prior, ok := stableZones[zone.StableID]; ok && zone.StableID != "" {
					add("stableId %q is used by zones %q and %q", zone.StableID, prior, zoneKey)
				} else if zone.StableID != "" {
					stableZones[zone.StableID] = zoneKey
				}
			}
		}
	}

	zoneByCode := map[string]string{}
	for key := range zones {
		parts := strings.Split(key, "/")
		zoneByCode[parts[len(parts)-1]] = key
	}
	assigned := map[string]string{}
	groups := map[string]RouteGroup{}
	for i, group := range m.Spec.Virtual.RouteGroups {
		code(fmt.Sprintf("spec.virtual.routeGroups[%d].code", i), group.Code)
		if _, ok := groups[group.Code]; ok && group.Code != "" {
			add("duplicate routeGroup code %q", group.Code)
		}
		groups[group.Code] = group
		if len(group.ZoneRefs) == 0 {
			add("routeGroup %q must reference at least one zone", group.Code)
		}
		seen := map[string]struct{}{}
		for _, ref := range group.ZoneRefs {
			if previous, ok := assigned[ref]; ok && previous != group.Code {
				add("zone %q belongs to multiple routeGroups %q and %q", ref, previous, group.Code)
			}
			assigned[ref] = group.Code
			if _, ok := seen[ref]; ok {
				add("routeGroup %q references zone %q more than once", group.Code, ref)
			}
			seen[ref] = struct{}{}
			if _, ok := zoneByCode[ref]; !ok {
				add("routeGroup %q references unknown zone %q", group.Code, ref)
			}
		}
	}

	servers := map[string]Server{}
	instances := map[string]string{}
	for i, server := range m.Spec.Servers {
		prefix := fmt.Sprintf("spec.servers[%d]", i)
		code(prefix+".serverId", server.ServerID)
		if _, ok := servers[server.ServerID]; ok && server.ServerID != "" {
			add("duplicate serverId %q", server.ServerID)
		}
		servers[server.ServerID] = server
		if server.InstanceRef == "" {
			add("%s.instanceRef is required", prefix)
		} else if len(server.InstanceRef) > 64 || !codePattern.MatchString(server.InstanceRef) {
			add("%s.instanceRef %q must match %s", prefix, server.InstanceRef, codePattern.String())
		} else if prior, ok := instances[server.InstanceRef]; ok {
			add("instanceRef %q is used by servers %q and %q", server.InstanceRef, prior, server.ServerID)
		} else {
			instances[server.InstanceRef] = server.ServerID
		}
		if server.Kind != "proxy" && server.Kind != "backend" {
			add("%s.kind must be proxy or backend", prefix)
		}
		if server.AgentRole != "bukkit" && server.AgentRole != "bungee" {
			add("%s.agentRole must be bukkit or bungee", prefix)
		}
		if server.Kind == "proxy" {
			if server.AgentRole != "bungee" {
				add("%s proxy must use agentRole bungee", prefix)
			}
			if server.ClusterRef == "" {
				add("%s proxy requires clusterRef", prefix)
			}
			if server.ZoneRef != "" {
				add("%s proxy cannot set zoneRef", prefix)
			}
		} else {
			if server.AgentRole != "bukkit" {
				add("%s backend must use agentRole bukkit", prefix)
			}
			if server.ZoneRef == "" {
				add("%s backend requires zoneRef", prefix)
			} else if _, ok := zoneByCode[server.ZoneRef]; !ok {
				add("%s references unknown zone %q", prefix, server.ZoneRef)
			}
		}
		if server.ClusterRef != "" {
			if _, ok := clusters[server.ClusterRef]; !ok {
				add("%s references unknown cluster %q", prefix, server.ClusterRef)
			}
		}
		if server.DesiredState == "" {
			add("%s.desiredState is required", prefix)
		} else if server.DesiredState != "active" && server.DesiredState != "pending" && server.DesiredState != "draining" && server.DesiredState != "archived" {
			add("%s.desiredState %q is invalid", prefix, server.DesiredState)
		}
		if server.IsDefaultEntry {
			if server.Kind != "backend" {
				add("%s default entry must be a backend", prefix)
			}
			if len(server.PoolRefs) == 0 {
				add("%s default entry must belong to a pool", prefix)
			}
		}
		checkRefs := func(kind string, refs []string, known map[string]struct{}) {
			seen := map[string]struct{}{}
			for _, ref := range refs {
				if _, ok := seen[ref]; ok {
					add("%s.%s references %q more than once", prefix, kind, ref)
				}
				seen[ref] = struct{}{}
				if _, ok := known[ref]; !ok {
					add("%s.%s references unknown %s %q", prefix, kind, kind, ref)
				}
			}
		}
		poolKeys := make(map[string]struct{}, len(m.Spec.Pools))
		for key := range m.Spec.Pools {
			poolKeys[key] = struct{}{}
		}
		groupKeys := make(map[string]struct{}, len(groups))
		for key := range groups {
			groupKeys[key] = struct{}{}
		}
		checkRefs("poolRefs", server.PoolRefs, poolKeys)
		checkRefs("routeGroupRefs", server.RouteGroupRefs, groupKeys)
	}
	for proxy, cluster := range proxyRefs {
		if server, ok := servers[proxy]; !ok {
			add("cluster %q references unknown proxy server %q", cluster, proxy)
		} else if server.Kind != "proxy" {
			add("cluster %q proxy %q must be kind proxy", cluster, proxy)
		} else if server.ClusterRef != cluster {
			add("cluster %q proxy %q belongs to %q", cluster, proxy, server.ClusterRef)
		}
	}

	poolKeys := make(map[string]struct{}, len(m.Spec.Pools))
	for key, pool := range m.Spec.Pools {
		code("spec.pools key", key)
		poolKeys[key] = struct{}{}
		seen := map[string]struct{}{}
		for _, member := range pool.Members {
			if _, ok := seen[member]; ok {
				add("pool %q contains server %q more than once", key, member)
			}
			seen[member] = struct{}{}
			server, ok := servers[member]
			if !ok {
				add("pool %q references unknown server %q", key, member)
				continue
			}
			if server.Kind != "backend" {
				add("pool %q member %q must be a backend", key, member)
			}
		}
	}
	routeCodes := map[string]struct{}{}
	for i, route := range m.Spec.Routes {
		prefix := fmt.Sprintf("spec.routes[%d]", i)
		if _, exists := routeCodes[route.Code]; exists && route.Code != "" {
			add("duplicate route code %q", route.Code)
		}
		routeCodes[route.Code] = struct{}{}
		code(prefix+".code", route.Code)
		if len(route.ProxyRefs) == 0 {
			add("%s.proxyRefs must contain at least one proxy", prefix)
		}
		routeProxies := map[string]bool{}
		for _, proxy := range route.ProxyRefs {
			if routeProxies[proxy] {
				add("%s.proxyRefs repeats proxy %q", prefix, proxy)
			}
			routeProxies[proxy] = true
			server, ok := servers[proxy]
			if !ok {
				add("%s references unknown proxy %q", prefix, proxy)
				continue
			}
			if server.Kind != "proxy" {
				add("%s proxy %q must be kind proxy", prefix, proxy)
			}
		}
		if _, ok := m.Spec.Pools[route.TargetPool]; !ok {
			add("%s.targetPool references unknown pool %q", prefix, route.TargetPool)
		}
		fallbackSeen := map[string]struct{}{}
		for _, fallback := range route.FallbackPools {
			if _, ok := fallbackSeen[fallback]; ok {
				add("%s.fallbackPools repeats pool %q", prefix, fallback)
			}
			fallbackSeen[fallback] = struct{}{}
			if _, ok := m.Spec.Pools[fallback]; !ok {
				add("%s.fallbackPools references unknown pool %q", prefix, fallback)
			}
			if fallback == route.TargetPool {
				add("%s.fallbackPools repeats targetPool %q", prefix, fallback)
			}
		}
	}
	strategy := m.Spec.Allocation.Strategy
	if strategy != "" && strategy != "least-loaded" && strategy != "round-robin" && strategy != "random" {
		add("spec.allocation.strategy %q is invalid", strategy)
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return fmt.Errorf("invalid Beacon topology: %s", strings.Join(errs, "; "))
	}
	return nil
}
