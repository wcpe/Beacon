package model

type ProxyLink struct {
	ID               uint   `gorm:"primaryKey" json:"id"`
	SourceClusterID  uint   `gorm:"uniqueIndex:uk_proxy_link,priority:1" json:"sourceClusterId"`
	Alias            string `gorm:"size:64;uniqueIndex:uk_proxy_link,priority:2" json:"alias"`
	TargetServerID   uint   `gorm:"index" json:"targetServerId"`
	TargetClusterID  uint   `gorm:"index" json:"targetClusterId"`
	TargetIdentityID uint   `json:"targetIdentityId"`
	EndpointKey      string `gorm:"size:320" json:"endpointKey"`
	TrustID          uint   `json:"trustId"`
	GrantedAtMicros  int64  `json:"grantedAtMicros"`
	Enabled          bool   `json:"enabled"`
	Revision         uint   `json:"revision"`
}

func (ProxyLink) TableName() string { return "proxy_link" }
