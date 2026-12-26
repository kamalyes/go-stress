package flow

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScenariosRoundTrip(t *testing.T) {
	in := []config.ScenarioConfig{
		{Name: "浏览", APIs: []string{"browse", "search"}, Concurrency: 20, TargetQPS: 200, RampUp: 5 * time.Second, Duration: time.Minute},
		{Name: "下单", APIs: []string{"order"}, Concurrency: 5, StartTime: 10 * time.Second,
			Stages: []config.Stage{{Duration: 20 * time.Second, TargetQPS: 10}, {Duration: 30 * time.Second, TargetQPS: 50, Mode: config.StageModeStep}}},
	}
	assert.Equal(t, in, scenariosToConfig(scenariosFromConfig(in)))
	assert.Nil(t, scenariosToConfig(scenariosFromConfig(nil)))
}

// TestRendezvousRoundTrip 集合点经流程协议往返不丢
func TestRendezvousRoundTrip(t *testing.T) {
	api := config.APIConfig{Name: "buy", URL: "http://x/buy", Rendezvous: &config.RendezvousConfig{Size: 30, Timeout: 3 * time.Second}}
	back := apiConfigToConfig(apiConfigFromConfig(api))
	require.NotNil(t, back.Rendezvous)
	assert.Equal(t, *api.Rendezvous, *back.Rendezvous)

	plain := apiConfigToConfig(apiConfigFromConfig(config.APIConfig{Name: "browse"}))
	assert.Nil(t, plain.Rendezvous)
}

// TestNetworkRoundTrip 出口 IP 与网络环境经流程往返不丢
func TestNetworkRoundTrip(t *testing.T) {
	in := &config.HTTPConfig{KeepAlive: true, Network: &config.NetworkConfig{
		SourceIPs: []string{"10.0.0.11", "10.0.0.12"}, Profile: "3g", DownloadKbps: 1600, UploadKbps: 768, Latency: 300 * time.Millisecond,
	}}
	in.TLS = &config.TLSConfig{CAFile: "/etc/ca.pem", CertFile: "/etc/c.pem", KeyFile: "/etc/c.key", InsecureSkipVerify: true}
	back := httpToConfig(httpFromConfig(in, parsePresence{httpKeepAlive: true}))
	require.NotNil(t, back.Network)
	assert.Equal(t, *in.Network, *back.Network)
	require.NotNil(t, back.TLS, "HTTPS 证书配置经流程往返不丢")
	assert.Equal(t, *in.TLS, *back.TLS)

	assert.Nil(t, httpToConfig(httpFromConfig(&config.HTTPConfig{}, parsePresence{})).Network)
}

// TestExtractorRoundTrip CSS 选择器提取器的选择器与属性经流程往返不丢
func TestExtractorRoundTrip(t *testing.T) {
	in := config.ExtractorConfig{Name: "csrf", Type: "CSS", Selector: "input[name=csrf_token]",
		Attribute: "value", MatchNumber: 2, Default: "x"}
	assert.Equal(t, in, extractorToConfig(extractorFromConfig(in)))
}

// TestEmbeddedResourcesRoundTrip 内嵌资源配置经流程往返不丢，未配置时保持为空
func TestEmbeddedResourcesRoundTrip(t *testing.T) {
	in := config.APIConfig{Name: "home", URL: "http://shop.test/", EmbeddedResources: &config.EmbeddedResourcesConfig{
		Concurrency: 4, Max: 20, AllHosts: true, Include: `\.css$`, Exclude: `ads`}}
	back := requestToAPI("home", requestFromAPI(in), "", nil, nil)
	require.NotNil(t, back.EmbeddedResources)
	assert.Equal(t, *in.EmbeddedResources, *back.EmbeddedResources)
	assert.Nil(t, requestToAPI("home", requestFromAPI(config.APIConfig{Name: "home"}), "", nil, nil).EmbeddedResources)
}

// TestHTTPCacheRoundTrip HTTP 缓存设置在场景与配置之间往返不丢
func TestHTTPCacheRoundTrip(t *testing.T) {
	in := &config.HTTPConfig{Cache: &config.HTTPCacheConfig{AlwaysRevalidate: true, ClearEachIteration: true, MaxEntries: 80}}
	back := httpToConfig(httpFromConfig(in, parsePresence{}))
	require.NotNil(t, back.Cache)
	assert.Equal(t, *in.Cache, *back.Cache)
	assert.Nil(t, httpToConfig(httpFromConfig(&config.HTTPConfig{}, parsePresence{})).Cache)
}
