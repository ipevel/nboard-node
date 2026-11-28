package xray

import (
	"encoding/json"
	"testing"

	"github.com/ipevel/nboard-node/internal/kernel"
	"github.com/ipevel/nboard-node/internal/model"
	"github.com/ipevel/nboard-node/internal/panel"
)

// tlsAlpn extracts streamSettings.tlsSettings.alpn from a built config's
// first inbound. Returns (value, present).
func tlsAlpn(t *testing.T, nc panel.NodeConfig) (any, bool) {
	t.Helper()
	cfg := buildConfig(testKernelCfg, testNodeSpec(&nc), testUsers, kernel.TLSCert{})
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	inbounds := parsed["inbounds"].([]interface{})
	ib := inbounds[0].(map[string]interface{})
	ss := ib["streamSettings"].(map[string]interface{})
	tsRaw, ok := ss["tlsSettings"]
	if !ok {
		return nil, false
	}
	ts := tsRaw.(map[string]interface{})
	alpn, ok := ts["alpn"]
	return alpn, ok
}

// TestBuildConfig_XHTTP_H3_ALPNPassThrough proves the panel-supplied
// alpn:["h3"] reaches xray's tlsSettings verbatim — the switch that turns
// XHTTP into a quic-go HTTP/3 UDP listener.
func TestBuildConfig_XHTTP_H3_ALPNPassThrough(t *testing.T) {
	nc := panel.NodeConfig{
		Protocol:   "vless",
		ServerPort: 56119,
		Network:    "xhttp",
		TLS:        1,
		TLSSettings: map[string]interface{}{
			"server_name": "pxc-hk-cm.88088008.xyz",
			"alpn":        []interface{}{"h3"},
		},
		NetworkSettings: map[string]interface{}{
			"mode": "auto",
			"path": "/yourpath",
		},
	}
	alpn, present := tlsAlpn(t, nc)
	if !present {
		t.Fatal("tlsSettings.alpn missing; panel h3 not passed through")
	}
	arr, ok := alpn.([]interface{})
	if !ok || len(arr) != 1 || arr[0] != "h3" {
		t.Fatalf("want alpn=[h3], got %#v", alpn)
	}
}

// TestBuildConfig_XHTTP_NoALPNOmitted ensures omitting alpn keeps the field
// absent so the node stays on TCP (no accidental QUIC).
func TestBuildConfig_XHTTP_NoALPNOmitted(t *testing.T) {
	nc := panel.NodeConfig{
		Protocol:   "vless",
		ServerPort: 56119,
		Network:    "xhttp",
		TLS:        1,
		TLSSettings: map[string]interface{}{
			"server_name": "pxc-hk-cm.88088008.xyz",
		},
		NetworkSettings: map[string]interface{}{
			"mode": "auto",
			"path": "/yourpath",
		},
	}
	if alpn, present := tlsAlpn(t, nc); present {
		t.Fatalf("alpn should be absent when panel omits it, got %#v", alpn)
	}
}

// TestBindsSharedUDPPort covers the transport/ALPN matrix that decides whether
// the old instance must release the UDP socket before the new one starts.
func TestBindsSharedUDPPort(t *testing.T) {
	cases := []struct {
		name string
		nc   *model.NodeSpec
		want bool
	}{
		{"nil", nil, false},
		{"tuic", &model.NodeSpec{Protocol: "tuic"}, true},
		{"hysteria2", &model.NodeSpec{Protocol: "hysteria2"}, true},
		{"xhttp+h3", &model.NodeSpec{Protocol: "vless", Network: "xhttp",
			TLSSettings: map[string]interface{}{"alpn": []interface{}{"h3"}}}, true},
		{"xhttp+alpn string h3", &model.NodeSpec{Protocol: "vless", Network: "xhttp",
			TLSSettings: map[string]interface{}{"alpn": "h3"}}, true},
		{"xhttp+no alpn", &model.NodeSpec{Protocol: "vless", Network: "xhttp"}, false},
		{"xhttp+h2", &model.NodeSpec{Protocol: "vless", Network: "xhttp",
			TLSSettings: map[string]interface{}{"alpn": []interface{}{"h2", "http/1.1"}}}, false},
		{"tcp+vision", &model.NodeSpec{Protocol: "vless", Network: "tcp"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := bindsSharedUDPPort(c.nc); got != c.want {
				t.Fatalf("bindsSharedUDPPort=%v want %v", got, c.want)
			}
		})
	}
}

// TestBuildConfig_NetworkSettingsALPN proves the panel's free-form JSON box
// (network_settings.alpn) drives h3 — this is the user-editable knob.
func TestBuildConfig_NetworkSettingsALPN(t *testing.T) {
	nc := panel.NodeConfig{
		Protocol:   "vless",
		ServerPort: 56119,
		Network:    "xhttp",
		TLS:        1,
		TLSSettings: map[string]interface{}{
			"server_name": "pxc-hk-cm.88088008.xyz",
		},
		NetworkSettings: map[string]interface{}{
			"mode": "auto",
			"path": "/yourpath",
			"alpn": []interface{}{"h3"},
		},
	}
	alpn, present := tlsAlpn(t, nc)
	if !present {
		t.Fatal("network_settings.alpn not honored")
	}
	arr, ok := alpn.([]interface{})
	if !ok || len(arr) != 1 || arr[0] != "h3" {
		t.Fatalf("want [h3], got %#v", alpn)
	}
	// and it must be treated as a shared-UDP (QUIC) transport
	if !bindsSharedUDPPort(testNodeSpec(&nc)) {
		t.Fatal("xhttp+network_settings.alpn=h3 should bind shared UDP port")
	}
}
