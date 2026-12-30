package model

import "time"

// TopologyRevision records an immutable topology document that Beacon has
// accepted or is in the process of applying. Runtime health and endpoints stay
// in AgentIdentity and AgentEndpoint rather than in this table.
type TopologyRevision struct {
	ID             uint       `gorm:"primaryKey;autoIncrement"`
	NamespaceID    uint       `gorm:"column:namespace_id;not null;uniqueIndex:uk_topology_revision,priority:1;index"`
	Revision       uint64     `gorm:"column:revision;not null;uniqueIndex:uk_topology_revision,priority:2;index"`
	SourcePath     string     `gorm:"column:source_path;size:256;not null;default:''"`
	SourceCommit   string     `gorm:"column:source_commit;size:64;not null"`
	ManifestDigest string     `gorm:"column:manifest_digest;size:64;not null"`
	ManifestJSON   string     `gorm:"column:manifest_json;type:text;not null"`
	Status         string     `gorm:"column:status;size:24;not null;index"`
	AppliedAt      *time.Time `gorm:"column:applied_at"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (TopologyRevision) TableName() string { return "topology_revision" }

const (
	TopologyRevisionPending    = "pending"
	TopologyRevisionApplying   = "applying"
	TopologyRevisionApplied    = "applied"
	TopologyRevisionFailed     = "failed"
	TopologyRevisionSuperseded = "superseded"
)

// RouteGroup is a virtual routing group. It intentionally stays separate from
// the physical Zone hierarchy so a merge or split can change routing without
// rewriting server identities or CoreLib zoneId values.
type RouteGroup struct {
	ID          uint   `gorm:"primaryKey;autoIncrement"`
	NamespaceID uint   `gorm:"column:namespace_id;not null;uniqueIndex:uk_route_group_code,priority:1;index"`
	Code        string `gorm:"column:code;size:64;not null;uniqueIndex:uk_route_group_code,priority:2"`
	DisplayName string `gorm:"column:display_name;size:128"`
	Lifecycle   string `gorm:"column:lifecycle;size:16;not null;default:active;index"`
	Revision    uint64 `gorm:"column:revision;not null;default:0"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (RouteGroup) TableName() string { return "route_group" }

// RouteGroupZone maps a virtual routing group to a physical zone.
type RouteGroupZone struct {
	ID           uint `gorm:"primaryKey;autoIncrement"`
	RouteGroupID uint `gorm:"column:route_group_id;not null;uniqueIndex:uk_route_group_zone,priority:1;index"`
	ZoneID       uint `gorm:"column:zone_id;not null;uniqueIndex:uk_route_group_zone,priority:2;index"`
	CreatedAt    time.Time
}

func (RouteGroupZone) TableName() string { return "route_group_zone" }

// TopologyPool is a declarative backend pool used by a route target.
type TopologyPool struct {
	ID          uint   `gorm:"primaryKey;autoIncrement"`
	NamespaceID uint   `gorm:"column:namespace_id;not null;uniqueIndex:uk_topology_pool_code,priority:1;index"`
	Code        string `gorm:"column:code;size:64;not null;uniqueIndex:uk_topology_pool_code,priority:2"`
	Lifecycle   string `gorm:"column:lifecycle;size:16;not null;default:active;index"`
	Revision    uint64 `gorm:"column:revision;not null;default:0"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (TopologyPool) TableName() string { return "topology_pool" }

// TopologyPoolMember maps a pool to a Beacon server primary key.
type TopologyPoolMember struct {
	ID        uint `gorm:"primaryKey;autoIncrement"`
	PoolID    uint `gorm:"column:pool_id;not null;uniqueIndex:uk_topology_pool_member,priority:1;index"`
	ServerPK  uint `gorm:"column:server_pk;not null;uniqueIndex:uk_topology_pool_member,priority:2;index"`
	CreatedAt time.Time
}

func (TopologyPoolMember) TableName() string { return "topology_pool_member" }

// TopologyRoute stores a declarative route and its target pool.
type TopologyRoute struct {
	ID           uint   `gorm:"primaryKey;autoIncrement"`
	NamespaceID  uint   `gorm:"column:namespace_id;not null;uniqueIndex:uk_topology_route_code,priority:1;index"`
	Code         string `gorm:"column:code;size:64;not null;uniqueIndex:uk_topology_route_code,priority:2"`
	TargetPoolID uint   `gorm:"column:target_pool_id;not null;index"`
	Lifecycle    string `gorm:"column:lifecycle;size:16;not null;default:active;index"`
	Revision     uint64 `gorm:"column:revision;not null;default:0"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (TopologyRoute) TableName() string { return "topology_route" }

// TopologyRouteProxy maps a route to a proxy server primary key.
type TopologyRouteProxy struct {
	ID        uint `gorm:"primaryKey;autoIncrement"`
	RouteID   uint `gorm:"column:route_id;not null;uniqueIndex:uk_topology_route_proxy,priority:1;index"`
	ServerPK  uint `gorm:"column:server_pk;not null;uniqueIndex:uk_topology_route_proxy,priority:2;index"`
	CreatedAt time.Time
}

func (TopologyRouteProxy) TableName() string { return "topology_route_proxy" }
