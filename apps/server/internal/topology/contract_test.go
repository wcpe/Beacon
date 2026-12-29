package topology

import (
	"strings"
	"testing"
)

func validManifestYAML() string {
	return `apiVersion: beacon.wcpe.dev/v1alpha1
kind: BeaconTopology
metadata:
  name: prod-routing
  namespace: prod
  environment: prod
spec:
  source:
    type: gitops
    repository: example/fleet-config
    path: environments/prod/topology.yaml
  physical:
    clusters:
      - code: prod-proxy
        kind: proxy
        proxies: [edge-north]
        regions:
          - code: main
            zones:
              - code: zone-1
                stableId: zone-1
  virtual:
    routeGroups:
      - code: prod-main
        zoneRefs: [zone-1]
  pools:
    lobby:
      members: [entry-east]
  servers:
    - serverId: edge-north
      instanceRef: prod-edge-north
      kind: proxy
      serviceRole: proxy
      agentRole: bungee
      clusterRef: prod-proxy
      desiredState: active
    - serverId: entry-east
      instanceRef: prod-entry-east
      kind: backend
      serviceRole: login
      agentRole: bukkit
      zoneRef: zone-1
      poolRefs: [lobby]
      routeGroupRefs: [prod-main]
      isDefaultEntry: true
      desiredState: active
  routes:
    - code: default-entry
      proxyRefs: [edge-north]
      targetPool: lobby
  allocation:
    strategy: least-loaded
    requireHealthy: true
    allowDraining: false
`
}

func TestParseYAMLValidTopology(t *testing.T) {
	manifest, err := ParseYAML([]byte(validManifestYAML()))
	if err != nil {
		t.Fatalf("ParseYAML() error = %v", err)
	}
	if manifest.Metadata.Namespace != "prod" || len(manifest.Spec.Servers) != 2 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
}

func TestParseYAMLRejectsRuntimeFields(t *testing.T) {
	input := strings.Replace(validManifestYAML(), "      desiredState: active\n  routes:", "      desiredState: active\n      endpoint: 127.0.0.1:25565\n  routes:", 1)
	if _, err := ParseYAML([]byte(input)); err == nil || !strings.Contains(err.Error(), "endpoint") {
		t.Fatalf("expected unknown endpoint field error, got %v", err)
	}
}

func TestValidateRejectsDuplicateServerID(t *testing.T) {
	input := strings.Replace(validManifestYAML(), "  routes:\n", "    - serverId: entry-east\n      instanceRef: duplicate\n      kind: backend\n      serviceRole: game\n      agentRole: bukkit\n      zoneRef: zone-1\n      desiredState: active\n  routes:\n", 1)
	if _, err := ParseYAML([]byte(input)); err == nil || !strings.Contains(err.Error(), "duplicate serverId") {
		t.Fatalf("expected duplicate serverId error, got %v", err)
	}
}

func TestValidateRejectsUnknownRouteGroupZone(t *testing.T) {
	input := strings.Replace(validManifestYAML(), "zoneRefs: [zone-1]", "zoneRefs: [zone-404]", 1)
	if _, err := ParseYAML([]byte(input)); err == nil || !strings.Contains(err.Error(), "unknown zone") {
		t.Fatalf("expected unknown zone error, got %v", err)
	}
}

func TestValidateAcceptsVirtualMerge(t *testing.T) {
	input := validManifestYAML()
	input = strings.Replace(input, "stableId: zone-1", "stableId: zone-1\n              - code: zone-2\n                stableId: zone-2", 1)
	input = strings.Replace(input, "zoneRefs: [zone-1]", "zoneRefs: [zone-1, zone-2]", 1)
	if _, err := ParseYAML([]byte(input)); err != nil {
		t.Fatalf("virtual merge should be valid, got %v", err)
	}
}

func TestValidateRejectsRouteFallbackTargetDuplicate(t *testing.T) {
	input := strings.Replace(validManifestYAML(), "targetPool: lobby\n", "targetPool: lobby\n      fallbackPools: [lobby]\n", 1)
	if _, err := ParseYAML([]byte(input)); err == nil || !strings.Contains(err.Error(), "fallbackPools repeats targetPool") {
		t.Fatalf("expected duplicate fallback error, got %v", err)
	}
}

func TestCanonicalDigestStableForMapOrder(t *testing.T) {
	first := strings.Replace(validManifestYAML(), "      desiredState: active\n  routes:", "      desiredState: active\n      tags:\n        tier: edge\n        owner: platform\n  routes:", 1)
	second := strings.Replace(validManifestYAML(), "      desiredState: active\n  routes:", "      desiredState: active\n      tags:\n        owner: platform\n        tier: edge\n  routes:", 1)
	one, err := ParseYAML([]byte(first))
	if err != nil {
		t.Fatalf("first ParseYAML() error = %v", err)
	}
	two, err := ParseYAML([]byte(second))
	if err != nil {
		t.Fatalf("second ParseYAML() error = %v", err)
	}
	d1, err := one.CanonicalDigest()
	if err != nil {
		t.Fatalf("first digest error = %v", err)
	}
	d2, err := two.CanonicalDigest()
	if err != nil {
		t.Fatalf("second digest error = %v", err)
	}
	if d1 != d2 {
		t.Fatalf("digest differs for map key order: %s != %s", d1, d2)
	}
}

func TestValidateRejectsAmbiguousZoneCode(t *testing.T) {
	input := strings.Replace(validManifestYAML(), "stableId: zone-1", "stableId: zone-1\n          - code: secondary\n            zones:\n              - code: zone-1\n                stableId: zone-2", 1)
	if _, err := ParseYAML([]byte(input)); err == nil || !strings.Contains(err.Error(), "zone code \"zone-1\"") {
		t.Fatalf("expected ambiguous zone code error, got %v", err)
	}
}

func TestValidateRejectsDefaultEntryWithoutPool(t *testing.T) {
	input := strings.Replace(validManifestYAML(), "      poolRefs: [lobby]\n", "", 1)
	if _, err := ParseYAML([]byte(input)); err == nil || !strings.Contains(err.Error(), "default entry must belong to a pool") {
		t.Fatalf("expected default pool error, got %v", err)
	}
}

func TestTopologyCrossSystemIdentityRules(t *testing.T) {
	for name, mutate := range map[string]func(*Manifest){
		"multiple groups for one zone": func(m *Manifest) {
			m.Spec.Virtual.RouteGroups = append(m.Spec.Virtual.RouteGroups, RouteGroup{Code: "other", ZoneRefs: []string{"zone-1"}})
		},
		"proxy in wrong cluster": func(m *Manifest) {
			m.Spec.Physical.Clusters = append(m.Spec.Physical.Clusters, Cluster{Code: "other"})
			m.Spec.Servers[0].ClusterRef = "other"
		},
		"duplicate proxy": func(m *Manifest) { m.Spec.Routes[0].ProxyRefs = []string{"edge-north", "edge-north"} },
		"oversize code": func(m *Manifest) {
			m.Metadata.Name = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		},
		"duplicate instance": func(m *Manifest) { m.Spec.Servers[1].InstanceRef = m.Spec.Servers[0].InstanceRef },
	} {
		t.Run(name, func(t *testing.T) {
			m, err := ParseYAML([]byte(validManifestYAML()))
			if err != nil {
				t.Fatal(err)
			}
			mutate(&m)
			if m.Validate() == nil {
				t.Fatal("invalid identity accepted")
			}
		})
	}
}
