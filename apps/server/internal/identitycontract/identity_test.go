package identitycontract

import (
	"testing"
	"time"
)

func validContract() *Contract {
	return &Contract{
		ContractVersion: Version,
		Namespace:       "prod",
		ServerID:        "game-1",
		Role:            "bukkit",
		JMInstanceID:    "jm-1",
		Physical:        PhysicalIdentity{BCCluster: "bc-a", Region: "area-1", Zone: "zone-1"},
		CoreLib:         CoreLibIdentity{ServerID: "game-1", ZoneID: "zone-1"},
		IdentityEpoch:   7,
		ObservedAt:      time.Now().UTC(),
	}
}

func expected() ExpectedIdentity {
	return ExpectedIdentity{Namespace: "prod", ServerID: "game-1", Role: "bukkit", BCCluster: "bc-a", Region: "area-1", Zone: "zone-1"}
}

func TestValidateVerified(t *testing.T) {
	got := Validate(validContract(), expected())
	if got.Status != StatusVerified || got.Reason != "" || got.Epoch != 7 {
		t.Fatalf("valid contract should verify, got %+v", got)
	}
}

func TestValidateLegacyIsAccepted(t *testing.T) {
	got := Validate(nil, expected())
	if got.Status != StatusLegacy || got.Reason == "" {
		t.Fatalf("missing contract should be legacy, got %+v", got)
	}
}

func TestValidateRejectsNamespaceAndPhysicalDrift(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*Contract)
	}{
		{"namespace", func(c *Contract) { c.Namespace = "test" }},
		{"zone", func(c *Contract) { c.Physical.Zone = "zone-2" }},
		{"corelib-server", func(c *Contract) { c.CoreLib.ServerID = "another" }},
		{"epoch", func(c *Contract) { c.IdentityEpoch = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := validContract()
			tc.mut(c)
			got := Validate(c, expected())
			if got.Status != StatusMismatch || got.Reason == "" {
				t.Fatalf("drift should mismatch, got %+v", got)
			}
		})
	}
}

func TestValidateAllowsUnassignedPhysicalPath(t *testing.T) {
	c := validContract()
	got := Validate(c, ExpectedIdentity{Namespace: "prod", ServerID: "game-1", Role: "bukkit"})
	if got.Status != StatusVerified {
		t.Fatalf("unassigned placement should remain verifiable, got %+v", got)
	}
}

func TestNumericDataZoneDoesNotChangePhysicalZone(t *testing.T) {
	c := validContract()
	c.CoreLib.ZoneID = "1"
	if got := Validate(c, expected()); got.Status != StatusVerified {
		t.Fatalf("independent data zone: %+v", got)
	}
}
