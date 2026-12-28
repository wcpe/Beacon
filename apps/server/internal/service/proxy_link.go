package service

import (
	"errors"
	"net"
	"regexp"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wcpe/Beacon/apps/server/internal/agentauth"
	"github.com/wcpe/Beacon/apps/server/internal/apperr"
	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/model"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
)

type proxyLinkReport struct {
	agent   string
	at      time.Time
	applied map[string]string
}

func (s *V2ControlPlaneService) RecordProxyLinks(identity agentauth.Identity, snapshot ProxyLinkSnapshot, actual map[string]string) {
	matched := make(map[string]string)
	for _, item := range snapshot.Links {
		if actual[item.Alias] == item.Address {
			matched[item.Alias] = item.Address
		}
	}
	s.linkReports.Store(identity.IdentityID, proxyLinkReport{agent: identity.ServerID, at: time.Now(), applied: matched})
}

type ProxyLinkView struct {
	model.ProxyLink
	State  string   `json:"state"`
	Synced []string `json:"synced"`
}

func (s *V2ControlPlaneService) ProxyLinkViews(clusterID uint) ([]ProxyLinkView, error) {
	cluster, err := s.proxyCluster(clusterID)
	if err != nil {
		return nil, err
	}
	links, err := s.clusterLinks(clusterID)
	if err != nil {
		return nil, err
	}
	var sources []model.AgentIdentity
	if err := s.db.Table("agent_identity AS ai").Select("ai.*").Joins("JOIN server AS src ON src.namespace_id = ai.namespace_id AND src.server_id = ai.server_id").
		Where("src.bc_cluster_id = ? AND src.kind = ? AND src.lifecycle = ? AND ai.status = ?", clusterID, model.ServerKindProxy, model.ServerLifecycleActive, model.AgentIdentityStatusActive).Order("ai.server_id").Scan(&sources).Error; err != nil {
		return nil, err
	}
	result := make([]ProxyLinkView, 0, len(links))
	for _, link := range links {
		state, address := s.linkStatus(cluster, link)
		view := ProxyLinkView{ProxyLink: link, State: state, Synced: []string{}}
		for _, agent := range sources {
			raw, ok := s.linkReports.Load(agent.IdentityID)
			if !ok || address == "" {
				continue
			}
			report := raw.(proxyLinkReport)
			if report.agent == string(agent.ServerID) && time.Since(report.at) < linkLease && report.applied[link.Alias] == address {
				view.Synced = append(view.Synced, report.agent)
			}
		}
		if len(view.Synced) > 0 && len(view.Synced) == len(sources) {
			view.State = "synced"
		}
		result = append(result, view)
	}
	return result, nil
}

const linkLease = 30 * time.Second

var proxyAlias = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,63}$")

type ProxyLinkChange struct {
	SourceClusterID  uint   `json:"sourceClusterId"`
	TargetServerID   uint   `json:"targetServerId"`
	EndpointKey      string `json:"endpointKey"`
	Alias            string `json:"alias"`
	Enabled          bool   `json:"enabled"`
	ExpectedRevision uint   `json:"expectedRevision"`
}

type ProxyDestination struct {
	Alias   string `json:"alias"`
	Address string `json:"address"`
}

type ProxyLinkSnapshot struct {
	Version int                `json:"version"`
	LeaseMs int64              `json:"leaseMs"`
	Links   []ProxyDestination `json:"links"`
	Warming []string           `json:"warming"`
}

func (s *V2ControlPlaneService) proxyCluster(id uint) (model.BCCluster, error) {
	var cluster model.BCCluster
	if id == 0 || s.db.First(&cluster, id).Error != nil {
		return cluster, apperr.ErrInvalidParam
	}
	space, err := findNamespaceByID(s.db, cluster.NamespaceID)
	if err != nil {
		return cluster, err
	}
	return cluster, ensureNamespaceRuntimeActive(space)
}

func (s *V2ControlPlaneService) linkEndpoint(link model.ProxyLink) (string, error) {
	var endpoint model.AgentEndpoint
	err := s.db.Where("agent_identity_id = ? AND endpoint_key = ? AND active = ?", link.TargetIdentityID, link.EndpointKey, true).First(&endpoint).Error
	if err != nil {
		return "", err
	}
	address := effectiveEndpointAddress(&endpoint)
	host, _, err := parseAddress(address)
	if err != nil || host == "*" || net.ParseIP(host).IsUnspecified() {
		return "", apperr.ErrInvalidParam
	}
	return address, nil
}

func (s *V2ControlPlaneService) authorizeLink(source model.BCCluster, link *model.ProxyLink) (model.Server, error) {
	var target model.Server
	if link.TargetServerID == 0 || s.db.First(&target, link.TargetServerID).Error != nil || !isServerActive(&target) || target.Kind != model.ServerKindProxy || target.BCClusterID == nil || source.NamespaceID == target.NamespaceID {
		return target, apperr.ErrInvalidParam
	}
	destination, err := s.proxyCluster(*target.BCClusterID)
	if err != nil || destination.NamespaceID != target.NamespaceID {
		return target, apperr.ErrForbidden
	}
	trust, err := findTrust(s.db, source.NamespaceID, target.NamespaceID, model.NamespaceTrustCapabilityProxyLink)
	if err != nil || trust == nil || trust.Status != model.NamespaceTrustStatusActive {
		return target, apperr.ErrForbidden
	}
	var identity model.AgentIdentity
	if err := s.db.Where("namespace_id = ? AND server_id = ? AND kind = ? AND status = ?", target.NamespaceID, target.ServerID, model.ServerKindProxy, model.AgentIdentityStatusActive).First(&identity).Error; err != nil {
		return target, apperr.ErrForbidden
	}
	var count int64
	if err := s.db.Model(&model.Server{}).Where("namespace_id = ? AND LOWER(server_id) = ?", source.NamespaceID, link.Alias).Count(&count).Error; err != nil {
		return target, err
	}
	if count != 0 {
		return target, apperr.ErrInvalidParam
	}
	if err := s.db.Model(&model.ProxyLink{}).Where("enabled = ? AND id <> ? AND (source_cluster_id = ? OR target_cluster_id = ?)", true, link.ID, destination.ID, source.ID).Count(&count).Error; err != nil {
		return target, err
	}
	if count != 0 {
		return target, apperr.ErrInvalidParam
	}
	link.TargetClusterID = destination.ID
	link.TargetIdentityID = identity.ID
	link.TrustID = trust.ID
	link.GrantedAtMicros = trust.GrantedAt.UnixMicro()
	return target, nil
}

func (s *V2ControlPlaneService) prepareProxyLink(input ProxyLinkChange) (model.ProxyLink, error) {
	var link model.ProxyLink
	if !proxyAlias.MatchString(input.Alias) || len(input.EndpointKey) > 320 || input.EndpointKey == "" {
		return link, apperr.ErrInvalidParam
	}
	source, err := s.proxyCluster(input.SourceClusterID)
	if err != nil {
		return link, err
	}
	err = s.db.Where("source_cluster_id = ? AND alias = ?", source.ID, input.Alias).First(&link).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return link, err
	}
	if link.Revision != input.ExpectedRevision {
		return link, apperr.ErrApprovalTargetChanged
	}
	link.Revision++
	link.Enabled = input.Enabled
	if !input.Enabled {
		if link.ID == 0 || link.TargetServerID != input.TargetServerID || link.EndpointKey != input.EndpointKey {
			return link, apperr.ErrInvalidParam
		}
		return link, nil
	}
	link.SourceClusterID, link.Alias, link.TargetServerID, link.EndpointKey = source.ID, input.Alias, input.TargetServerID, input.EndpointKey
	if _, err = s.authorizeLink(source, &link); err != nil {
		return link, err
	}
	_, err = s.linkEndpoint(link)
	return link, err
}

func (s *V2ControlPlaneService) RequestProxyLink(change ProxyLinkChange, reason, key string, principal auth.Principal) (ApprovalTicketView, error) {
	link, err := s.prepareProxyLink(change)
	if err != nil {
		return ApprovalTicketView{}, err
	}
	cluster, err := s.proxyCluster(link.SourceClusterID)
	if err != nil {
		return ApprovalTicketView{}, err
	}
	payload := baseApprovalPayload(authz.OperationTopologyProxyLink, principal.AuditRef(), "mcp")
	payload["change"], payload["link"] = change, link
	return s.requestApproval(authz.OperationTopologyProxyLink, model.TargetTypeNamespace, strconv.FormatUint(uint64(cluster.NamespaceID), 10), key, reason, "mcp", payload, principal)
}

func (s *V2ControlPlaneService) applyProxyLink(req authz.ApprovalRequest, permit authz.Permit) error {
	if err := ensurePermit(permit, authz.OperationTopologyProxyLink); err != nil {
		return err
	}
	var payload struct {
		Change   ProxyLinkChange
		Link     model.ProxyLink
		Operator string
	}
	if err := decodeApprovalPayload(req.Payload, &payload); err != nil {
		return err
	}
	var clusters []model.BCCluster
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", []uint{payload.Link.SourceClusterID, payload.Link.TargetClusterID}).Order("id").Find(&clusters).Error; err != nil {
		return err
	}
	link, err := s.prepareProxyLink(payload.Change)
	if err != nil || link != payload.Link {
		return apperr.ErrApprovalTargetChanged
	}
	source, err := s.proxyCluster(link.SourceClusterID)
	if err != nil || req.Operation.ResourceID != strconv.FormatUint(uint64(source.NamespaceID), 10) {
		return apperr.ErrApprovalTargetChanged
	}
	if link.ID == 0 {
		if err = s.db.Create(&link).Error; err != nil {
			return err
		}
	} else {
		update := s.db.Model(&model.ProxyLink{}).Where("id = ? AND revision = ?", link.ID, link.Revision-1).
			Select("source_cluster_id", "alias", "target_server_id", "target_cluster_id", "target_identity_id", "endpoint_key", "trust_id", "granted_at_micros", "enabled", "revision").
			Updates(&link)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return apperr.ErrApprovalTargetChanged
		}
	}
	return createAudit(s.db, model.AuditLog{Operator: payload.Operator, Action: authz.OperationTopologyProxyLink, TargetType: model.TargetTypeNamespace, TargetRef: req.Operation.ResourceID, Detail: auditJSON(link), Result: model.ResultOK, ClientIP: "mcp"})
}

func (s *V2ControlPlaneService) linkStatus(source model.BCCluster, link model.ProxyLink) (string, string) {
	if !link.Enabled {
		return "revoked", ""
	}
	current := link
	target, err := s.authorizeLink(source, &current)
	if err != nil || link != current {
		return "revoked", ""
	}
	address, err := s.linkEndpoint(link)
	if err != nil || s.runtime == nil || target.Draining {
		return "unavailable", ""
	}
	ns, err := findNamespaceByID(s.db, target.NamespaceID)
	if err != nil {
		return "unavailable", ""
	}
	instance := s.runtime.Get(ns.Code, target.ServerID)
	if instance == nil && s.DirectoryWarmup != nil && time.Now().Before(s.DirectoryWarmup.until) {
		return "warming", ""
	}
	if instance == nil || instance.Status != runtime.StatusOnline {
		return "unavailable", ""
	}
	return "configured", address
}

func (s *V2ControlPlaneService) clusterLinks(id uint) ([]model.ProxyLink, error) {
	var links []model.ProxyLink
	err := s.db.Where("source_cluster_id = ?", id).Order("alias").Find(&links).Error
	return links, err
}

func (s *V2ControlPlaneService) ProxyLinksFor(identity agentauth.Identity) (ProxyLinkSnapshot, error) {
	result := ProxyLinkSnapshot{Version: 1, LeaseMs: linkLease.Milliseconds(), Links: []ProxyDestination{}, Warming: []string{}}
	if identity.Kind != model.ServerKindProxy || identity.IdentityID == "" {
		return result, apperr.ErrForbidden
	}
	var server model.Server
	err := s.db.Where("namespace_id = ? AND server_id = ? AND kind = ?", identity.NamespaceID, identity.ServerID, model.ServerKindProxy).First(&server).Error
	if err != nil || !isServerActive(&server) || server.BCClusterID == nil {
		return result, apperr.ErrForbidden
	}
	var agent model.AgentIdentity
	if err = s.db.Where("identity_id = ? AND namespace_id = ? AND server_id = ? AND kind = ? AND status = ?", identity.IdentityID, identity.NamespaceID, identity.ServerID, identity.Kind, model.AgentIdentityStatusActive).First(&agent).Error; err != nil {
		return result, apperr.ErrForbidden
	}
	source, err := s.proxyCluster(*server.BCClusterID)
	if err != nil || source.NamespaceID != identity.NamespaceID {
		return result, apperr.ErrForbidden
	}
	links, err := s.clusterLinks(source.ID)
	if err != nil {
		return result, err
	}
	for _, link := range links {
		state, address := s.linkStatus(source, link)
		switch state {
		case "configured":
			result.Links = append(result.Links, ProxyDestination{Alias: link.Alias, Address: address})
		case "warming":
			result.Warming = append(result.Warming, link.Alias)
		}
	}
	return result, nil
}
