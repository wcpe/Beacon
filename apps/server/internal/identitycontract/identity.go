// Package identitycontract defines the versioned identity payload shared by
// CoreLib, Beacon and JianManager. The package intentionally has no transport
// or persistence dependencies so every control-plane boundary can validate the
// same contract.
package identitycontract

import (
	"fmt"
	"strings"
	"time"
)

// Version is the first wire-compatible identity contract version.
const Version = 1

// Status describes the result of Beacon's identity check.
const (
	StatusVerified = "verified"
	StatusLegacy   = "legacy"
	StatusMismatch = "mismatch"
)

// PhysicalIdentity identifies the Beacon topology path for an instance.
type PhysicalIdentity struct {
	BCCluster string `json:"bcCluster"`
	Region    string `json:"region"`
	Zone      string `json:"zone"`
}

// CoreLibIdentity is the identity observed by CoreLib. zoneId is kept as a
// string because CoreLib installations use both numeric and stable code IDs.
type CoreLibIdentity struct {
	ServerID string `json:"serverId"`
	ZoneID   string `json:"zoneId"`
}

// Contract is the cross-system identity contract. All JSON field names are
// deliberately explicit to keep the Go model compatible with CoreLib/JM.
type Contract struct {
	ContractVersion int              `json:"contractVersion"`
	Namespace       string           `json:"namespace"`
	ServerID        string           `json:"serverId"`
	Role            string           `json:"role"`
	JMInstanceID    string           `json:"jmInstanceId"`
	Physical        PhysicalIdentity `json:"physical"`
	CoreLib         CoreLibIdentity  `json:"corelib"`
	IdentityEpoch   uint64           `json:"identityEpoch"`
	ObservedAt      time.Time        `json:"observedAt"`
}

// ExpectedIdentity is Beacon's authoritative view assembled from the
// namespace/server/zone tables and the authenticated agent identity.
type ExpectedIdentity struct {
	Namespace string
	ServerID  string
	Role      string
	BCCluster string
	Region    string
	Zone      string
}

// Result is the readable consistency status that is exposed in the runtime
// instance view and can be consumed by JM.
type Result struct {
	Status  string
	Reason  string
	Version int
	Epoch   uint64
}

// Validate checks a supplied contract against Beacon's authoritative identity.
// A nil contract is accepted for backwards compatibility and is explicitly
// reported as legacy. Authoritative physical fields are compared only when
// Beacon has a placement for the server, which allows an unassigned server to
// register during the existing placement workflow.
func Validate(c *Contract, expected ExpectedIdentity) Result {
	if c == nil {
		return Result{Status: StatusLegacy, Reason: "identity contract missing"}
	}
	result := Result{Status: StatusVerified, Version: c.ContractVersion, Epoch: c.IdentityEpoch}
	if c.ContractVersion != Version {
		return mismatch(result, fmt.Sprintf("unsupported contractVersion %d", c.ContractVersion))
	}
	if strings.TrimSpace(c.Namespace) == "" || strings.TrimSpace(c.ServerID) == "" || strings.TrimSpace(c.Role) == "" {
		return mismatch(result, "namespace, serverId and role are required")
	}
	if c.IdentityEpoch == 0 {
		return mismatch(result, "identityEpoch must be greater than zero")
	}
	if c.ObservedAt.IsZero() {
		return mismatch(result, "observedAt is required")
	}
	if expected.Namespace != "" && c.Namespace != expected.Namespace {
		return mismatch(result, "namespace does not match Beacon topology")
	}
	if expected.ServerID != "" && c.ServerID != expected.ServerID {
		return mismatch(result, "serverId does not match Beacon topology")
	}
	if expected.Role != "" && c.Role != expected.Role {
		return mismatch(result, "role does not match Beacon topology")
	}
	if c.CoreLib.ServerID != "" && c.CoreLib.ServerID != c.ServerID {
		return mismatch(result, "corelib.serverId does not match serverId")
	}
	// Once placement is authoritative, each supplied physical field must be exact.
	// An unassigned server may omit the physical path until Beacon assigns it.
	if expected.BCCluster != "" && c.Physical.BCCluster != expected.BCCluster {
		return mismatch(result, "physical.bcCluster does not match Beacon topology")
	}
	if expected.Region != "" && c.Physical.Region != expected.Region {
		return mismatch(result, "physical.region does not match Beacon topology")
	}
	if expected.Zone != "" {
		if c.Physical.Zone != expected.Zone {
			return mismatch(result, "physical.zone does not match Beacon topology")
		}
		// CoreLib 的数据分区键可为数字，物理区代码由 Beacon 独立维护。
	}
	return result
}

func mismatch(result Result, reason string) Result {
	result.Status = StatusMismatch
	result.Reason = reason
	return result
}
