package agent

import (
	"net"
	"strings"

	"github.com/komari-monitor/komari/internal/config"
	v2 "github.com/komari-monitor/komari/protocol/v2"
)

// normalizeEndpoint 规范化下发给 Agent 的面板端点，避免无协议头的裸域名导致 Agent 解析失败
func normalizeEndpoint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}

	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "https://"):
		trimmed = "https://" + trimmed[len("https://"):]
	case strings.HasPrefix(lower, "http://"):
		trimmed = "http://" + trimmed[len("http://"):]
	case strings.HasPrefix(lower, "wss://"):
		trimmed = "https://" + trimmed[len("wss://"):]
	case strings.HasPrefix(lower, "ws://"):
		trimmed = "http://" + trimmed[len("ws://"):]
	default:
		authority := trimmed
		if idx := strings.IndexAny(authority, "/?#"); idx >= 0 {
			authority = authority[:idx]
		}
		scheme := "https://"
		if _, port, err := net.SplitHostPort(authority); err == nil {
			if port != "443" {
				scheme = "http://"
			}
		} else {
			cleanHost := strings.Trim(authority, "[]")
			if strings.EqualFold(cleanHost, "localhost") || net.ParseIP(cleanHost) != nil {
				scheme = "http://"
			}
		}
		trimmed = scheme + trimmed
	}

	return strings.TrimRight(trimmed, "/")
}

// GetConfiguredEndpoints 获取主控配置的主备端点列表
func GetConfiguredEndpoints() []string {
	var endpoints []string
	seen := make(map[string]bool)
	appendEndpoint := func(raw string) {
		normalized := normalizeEndpoint(raw)
		if normalized != "" && !seen[normalized] {
			seen[normalized] = true
			endpoints = append(endpoints, normalized)
		}
	}

	primary, _ := config.GetAs[string]("agent_primary_endpoint")
	if primary == "" {
		primary, _ = config.GetAs[string]("script_domain")
	}
	for _, part := range strings.Split(primary, ",") {
		appendEndpoint(part)
	}

	backupsStr, _ := config.GetAs[string]("agent_backup_endpoints")
	for _, ep := range strings.Split(backupsStr, "\n") {
		for _, part := range strings.Split(ep, ",") {
			appendEndpoint(part)
		}
	}
	return endpoints
}

// SyncClientEndpoints 向指定客户端下发主备地址池
func SyncClientEndpoints(clientUUID string) {
	if clientUUID == "" {
		return
	}
	eps := GetConfiguredEndpoints()
	if len(eps) == 0 {
		return
	}
	DispatchV2Event(clientUUID, v2.MethodAgentEndpoints, v2.EndpointsParams{
		Endpoints: eps,
	})
}

// SyncAllClientEndpoints 广播向所有在线客户端下发最新地址池
func SyncAllClientEndpoints() {
	eps := GetConfiguredEndpoints()
	if len(eps) == 0 {
		return
	}
	for _, uuid := range GetAllOnlineUUIDs() {
		DispatchV2Event(uuid, v2.MethodAgentEndpoints, v2.EndpointsParams{
			Endpoints: eps,
		})
	}
}
