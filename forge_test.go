package traefik_laravel_forge

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/traefik/genconf/dynamic"
)

const (
	testAPIToken     = "test-token"
	testOrganization = "test-org"
)

// -- Config / lifecycle tests (yaegi-compatible, no testify) --

func TestNew(t *testing.T) {
	config := CreateConfig()
	config.PollInterval = "10s"
	config.APIToken = testAPIToken
	config.Organization = testOrganization

	provider, err := New(context.Background(), config, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err = provider.Stop(); err != nil {
			t.Fatal(err)
		}
	})
	if err = provider.Init(); err != nil {
		t.Fatal(err)
	}
}

func TestNewMissingAPIToken(t *testing.T) {
	config := CreateConfig()
	config.APIToken = ""
	config.Organization = testOrganization
	_, err := New(context.Background(), config, "test")
	if err == nil {
		t.Fatal("expected error for missing API token, got nil")
	}
}

func TestNewMissingOrganization(t *testing.T) {
	config := CreateConfig()
	config.APIToken = testAPIToken
	config.Organization = ""
	_, err := New(context.Background(), config, "test")
	if err == nil {
		t.Fatal("expected error for missing organization, got nil")
	}
}

func TestNewInvalidPollInterval(t *testing.T) {
	config := CreateConfig()
	config.PollInterval = "invalid"
	config.APIToken = testAPIToken
	config.Organization = testOrganization
	_, err := New(context.Background(), config, "test")
	if err == nil {
		t.Fatal("expected error for invalid poll interval, got nil")
	}
}

func TestInitPollIntervalZero(t *testing.T) {
	config := CreateConfig()
	config.PollInterval = "0s"
	config.APIToken = testAPIToken
	config.Organization = testOrganization
	p, err := New(context.Background(), config, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Init(); err == nil {
		t.Fatal("expected error for zero poll interval in Init, got nil")
	}
}

func TestInitPollIntervalTooShort(t *testing.T) {
	config := CreateConfig()
	config.PollInterval = "5s"
	config.APIToken = testAPIToken
	config.Organization = testOrganization
	p, err := New(context.Background(), config, "test")
	if err != nil {
		t.Fatal(err)
	}
	err = p.Init()
	if err == nil {
		t.Fatal("expected error for poll interval < 10s in Init, got nil")
	}
	if !strings.Contains(err.Error(), "at least 10s") {
		t.Fatalf("expected error containing %q, got: %v", "at least 10s", err)
	}
}

func TestInitPollIntervalValid(t *testing.T) {
	config := CreateConfig()
	config.PollInterval = "10s"
	config.APIToken = testAPIToken
	config.Organization = testOrganization
	p, err := New(context.Background(), config, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Init(); err != nil {
		t.Fatalf("unexpected error for 10s poll interval: %v", err)
	}
}

func TestInitAllowedSitePorts(t *testing.T) {
	tests := []struct {
		name    string
		ports   []int
		wantErr bool
	}{
		{name: "unset", ports: nil},
		{name: "valid ports", ports: []int{3000, 8080}},
		{name: "zero", ports: []int{3000, 0}, wantErr: true},
		{name: "above range", ports: []int{65536}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := CreateConfig()
			config.APIToken = testAPIToken
			config.Organization = testOrganization
			config.AllowedSitePorts = tt.ports
			p, err := New(context.Background(), config, "test")
			if err != nil {
				t.Fatal(err)
			}
			err = p.Init()
			if tt.wantErr && err == nil {
				t.Fatalf("expected Init error for allowedSitePorts=%v", tt.ports)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected Init error for allowedSitePorts=%v: %v", tt.ports, err)
			}
		})
	}
}

func TestTraefikIDStoredOnProvider(t *testing.T) {
	config := CreateConfig()
	config.PollInterval = "10s"
	config.APIToken = testAPIToken
	config.Organization = testOrganization
	config.TraefikID = "lb01"
	p, err := New(context.Background(), config, "test")
	if err != nil {
		t.Fatal(err)
	}
	if p.traefikID != "lb01" {
		t.Errorf("traefikID = %q, want %q", p.traefikID, "lb01")
	}
}

// -- ParseTagConfig unit tests --

func TestParseTagConfig(t *testing.T) {
	tests := []struct {
		tag       string
		wantKey   string
		wantValue string
		wantOK    bool
	}{
		{"traefik:cert-resolver=letsencrypt", "cert-resolver", "letsencrypt", true},
		{"traefik:tls=true", "tls", "true", true},
		{"traefik:tls=false", "tls", "false", true},
		{"traefik:enabled", "enabled", "true", true},
		{"traefik:key=value=extra", "key", "value=extra", true},
		{"production", "", "", false},
		{"", "", "", false},
		{"traefik:", "", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			key, value, ok := ParseTagConfig(tt.tag)
			if ok != tt.wantOK {
				t.Errorf("ok = %v, want %v", ok, tt.wantOK)
			}
			if key != tt.wantKey {
				t.Errorf("key = %q, want %q", key, tt.wantKey)
			}
			if value != tt.wantValue {
				t.Errorf("value = %q, want %q", value, tt.wantValue)
			}
		})
	}
}

// -- ParseServerTags unit tests --

func TestParseServerTags(t *testing.T) {
	tests := []struct {
		name                string
		tags                []string
		wantUpstreamHost    string
		wantUpstreamPort    int
		wantUpstreamPortSet bool
		wantTraefikID       string
	}{
		{
			name:                "upstream host and port",
			tags:                []string{"traefik:upstream-host=10.0.1.10", "traefik:upstream-port=8080"},
			wantUpstreamHost:    "10.0.1.10",
			wantUpstreamPort:    8080,
			wantUpstreamPortSet: true,
		},
		{
			name:             "host only — port defaults to 80",
			tags:             []string{"traefik:upstream-host=192.168.1.50"},
			wantUpstreamHost: "192.168.1.50",
			wantUpstreamPort: 80,
		},
		{
			name:                "port only — host empty",
			tags:                []string{"traefik:upstream-port=9090"},
			wantUpstreamPort:    9090,
			wantUpstreamPortSet: true,
		},
		{
			name:                "explicit port 80 still counts as set",
			tags:                []string{"traefik:upstream-port=80"},
			wantUpstreamPort:    80,
			wantUpstreamPortSet: true,
		},
		{
			name:             "invalid port is ignored and does not count as set",
			tags:             []string{"traefik:upstream-port=80x"},
			wantUpstreamPort: 80,
		},
		{
			name:                "a later invalid port leaves the earlier valid one set",
			tags:                []string{"traefik:upstream-port=9090", "traefik:upstream-port=999999"},
			wantUpstreamPort:    9090,
			wantUpstreamPortSet: true,
		},
		{
			name:             "traefik-id",
			tags:             []string{"traefik:upstream-host=10.0.1.10", "traefik:traefik-id=lb01"},
			wantUpstreamHost: "10.0.1.10",
			wantUpstreamPort: 80,
			wantTraefikID:    "lb01",
		},
		{
			name:             "no traefik tags",
			tags:             []string{"production", "app-server"},
			wantUpstreamPort: 80,
		},
		{
			name:             "empty tags",
			tags:             []string{},
			wantUpstreamPort: 80,
		},
		{
			name:                "lb-host/lb-port aliases",
			tags:                []string{"traefik:lb-host=10.0.0.1", "traefik:lb-port=3000"},
			wantUpstreamHost:    "10.0.0.1",
			wantUpstreamPort:    3000,
			wantUpstreamPortSet: true,
		},
		{
			name:                "loadbalancer aliases",
			tags:                []string{"traefik:loadbalancer-host=10.0.0.2", "traefik:loadbalancer-port=4000"},
			wantUpstreamHost:    "10.0.0.2",
			wantUpstreamPort:    4000,
			wantUpstreamPortSet: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseServerTags(tt.tags)
			if got.UpstreamHost != tt.wantUpstreamHost {
				t.Errorf("UpstreamHost = %q, want %q", got.UpstreamHost, tt.wantUpstreamHost)
			}
			if got.UpstreamPort != tt.wantUpstreamPort {
				t.Errorf("UpstreamPort = %d, want %d", got.UpstreamPort, tt.wantUpstreamPort)
			}
			if got.UpstreamPortSet != tt.wantUpstreamPortSet {
				t.Errorf("UpstreamPortSet = %v, want %v", got.UpstreamPortSet, tt.wantUpstreamPortSet)
			}
			if got.TraefikID != tt.wantTraefikID {
				t.Errorf("TraefikID = %q, want %q", got.TraefikID, tt.wantTraefikID)
			}
		})
	}
}

// TestParseServerTagsUpstreamHostSafety pins the characters an upstream-host
// tag may contain. A newline must not be copied into a log line, and a
// bracketed IPv6 literal must still be used as the backend host.
func TestParseServerTagsUpstreamHostSafety(t *testing.T) {
	keys := []string{"upstream-host", "upstreamhost", "lb-host", "loadbalancer-host"}
	rejected := []string{
		"10.0.0.1\nforged",
		"10.0.0.1\rforged",
		"10.0.0.1\u2028forged",
		"host:8080",
		"2001:db8::1",
		"[2001:db8::1]:80",
		"10.0.0.1/24",
		"user@host",
		"[fe80::1%eth0]",
		"[10.0.0.1]",
	}
	accepted := []struct{ value, want string }{
		{"app-01.internal_lan", "app-01.internal_lan"},
		{"10.0.1.10", "10.0.1.10"},
		{"[2001:db8::1]", "[2001:db8::1]"},
		{"[fd00::10]", "[fd00::10]"},
	}
	for _, key := range keys {
		for _, value := range rejected {
			got := ParseServerTags([]string{"traefik:" + key + "=" + value})
			if got.UpstreamHost != "" {
				t.Errorf("traefik:%s=%q accepted as %q", key, value, got.UpstreamHost)
			}
		}
		for _, acc := range accepted {
			got := ParseServerTags([]string{"traefik:" + key + "=" + acc.value})
			if got.UpstreamHost != acc.want {
				t.Errorf("traefik:%s=%q host = %q, want %q", key, acc.value, got.UpstreamHost, acc.want)
			}
		}
	}
}

// -- buildHostRule unit tests --

func TestBuildHostRule(t *testing.T) {
	tests := []struct {
		name     string
		hosts    []string
		wildcard []string
		want     string
	}{
		{
			name:  "single host",
			hosts: []string{"example.com"},
			want:  "Host(`example.com`)",
		},
		{
			name:  "multiple hosts",
			hosts: []string{"example.com", "www.example.com"},
			want:  "Host(`example.com`) || Host(`www.example.com`)",
		},
		{
			name:     "host with wildcard",
			hosts:    []string{"example.com"},
			wildcard: []string{"example.com"},
			want:     `Host(` + "`example.com`" + `) || HostRegexp(` + "`^[^.]+\\.example\\.com$`" + `)`,
		},
		{
			name:     "multiple hosts one wildcard",
			hosts:    []string{"example.com", "other.com"},
			wildcard: []string{"example.com"},
			want: "Host(`example.com`) || Host(`other.com`) || " +
				"HostRegexp(`^[^.]+\\.example\\.com$`)",
		},
		{
			name:  "empty",
			hosts: []string{},
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildHostRule(tt.hosts, tt.wildcard)
			if got != tt.want {
				t.Errorf("buildHostRule() = %q, want %q", got, tt.want)
			}
		})
	}
}

// -- buildTagMap unit tests --

func TestBuildTagMap(t *testing.T) {
	included := []any{
		map[string]any{
			"type": "tags",
			"id":   "1",
			"attributes": map[string]any{
				"name": "traefik:upstream-host=10.0.0.1",
			},
		},
		map[string]any{
			"type": "tags",
			"id":   "2",
			"attributes": map[string]any{
				"name": "production",
			},
		},
		// non-tag item should be ignored
		map[string]any{
			"type": "servers",
			"id":   "3",
		},
		// item with empty ID should be ignored
		map[string]any{
			"type":       "tags",
			"id":         "",
			"attributes": map[string]any{"name": "orphan"},
		},
	}

	got := buildTagMap(included)

	if got["1"] != "traefik:upstream-host=10.0.0.1" {
		t.Errorf("tag 1 = %q, want %q", got["1"], "traefik:upstream-host=10.0.0.1")
	}
	if got["2"] != "production" {
		t.Errorf("tag 2 = %q, want %q", got["2"], "production")
	}
	if _, exists := got["3"]; exists {
		t.Error("non-tag item should not appear in tag map")
	}
	if len(got) != 2 {
		t.Errorf("tag map length = %d, want 2", len(got))
	}
}

// -- parseSiteTags unit tests --

func TestParseSiteTags(t *testing.T) {
	defaults := siteDefaults{
		CertResolver: "cloudflare",
		SitesEnabled: true,
		HTTPRedirect: true,
		Port:         80,
	}

	t.Run("no tags — all defaults applied", func(t *testing.T) {
		got := parseSiteTags(nil, defaults)
		if !got.Enabled {
			t.Error("Enabled should be true by default")
		}
		if got.CertResolver != "cloudflare" {
			t.Errorf("CertResolver = %q, want %q", got.CertResolver, "cloudflare")
		}
		if !got.EnableTLS {
			t.Error("EnableTLS should be true when CertResolver is set")
		}
		if got.Port != 80 {
			t.Errorf("Port = %d, want 80", got.Port)
		}
		if !got.HTTPRedirect {
			t.Error("HTTPRedirect should be true by default")
		}
	})

	t.Run("enabled=false disables site", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:enabled=false"}, defaults)
		if got.Enabled {
			t.Error("Enabled should be false after tag override")
		}
	})

	t.Run("cert-resolver override also sets EnableTLS", func(t *testing.T) {
		noTLSDefaults := siteDefaults{SitesEnabled: true, HTTPRedirect: false, Port: 80}
		got := parseSiteTags([]string{"traefik:cert-resolver=letsencrypt"}, noTLSDefaults)
		if got.CertResolver != "letsencrypt" {
			t.Errorf("CertResolver = %q, want letsencrypt", got.CertResolver)
		}
		if !got.EnableTLS {
			t.Error("EnableTLS should be true when cert-resolver tag is set")
		}
	})

	t.Run("tls=false overrides cert resolver", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:tls=false"}, defaults)
		if got.EnableTLS {
			t.Error("EnableTLS should be false after tls=false tag")
		}
	})

	t.Run("port override not in allowlist is ignored", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:port=3000"}, defaults)
		if got.Port != 80 {
			t.Errorf("Port = %d, want 80", got.Port)
		}
	})

	t.Run("port override in allowlist", func(t *testing.T) {
		allowed := defaults
		allowed.AllowedPorts = []int{3000, 8080}
		got := parseSiteTags([]string{"traefik:port=3000"}, allowed)
		if got.Port != 3000 {
			t.Errorf("Port = %d, want 3000", got.Port)
		}
		got = parseSiteTags([]string{"traefik:port=6379"}, allowed)
		if got.Port != 80 {
			t.Errorf("Port = %d, want 80 for a port outside the allowlist", got.Port)
		}
	})

	t.Run("port override equal to default is accepted", func(t *testing.T) {
		serverPort := defaults
		serverPort.Port = 8080
		got := parseSiteTags([]string{"traefik:port=8080"}, serverPort)
		if got.Port != 8080 {
			t.Errorf("Port = %d, want 8080", got.Port)
		}
	})

	t.Run("http-redirect=false overrides global", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:http-redirect=false"}, defaults)
		if got.HTTPRedirect {
			t.Error("HTTPRedirect should be false after tag override")
		}
	})

	t.Run("entrypoints parsed", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:entrypoints=web,websecure"}, defaults)
		if len(got.EntryPoints) != 2 || got.EntryPoints[0] != "web" || got.EntryPoints[1] != "websecure" {
			t.Errorf("EntryPoints = %v, want [web websecure]", got.EntryPoints)
		}
	})

	t.Run("aliases parsed", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:aliases=api.example.com,app.example.com"}, defaults)
		if len(got.Aliases) != 2 {
			t.Errorf("Aliases = %v, want 2 entries", got.Aliases)
		}
	})

	t.Run("middlewares and middleware alias", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:middlewares=auth,rate-limit"}, defaults)
		if len(got.Middlewares) != 2 || got.Middlewares[0] != "auth" {
			t.Errorf("Middlewares = %v, want [auth rate-limit]", got.Middlewares)
		}
	})

	t.Run("forge-domain opt-in", func(t *testing.T) {
		got := parseSiteTags([]string{"traefik:forge-domain=true"}, defaults)
		if !got.IncludeForgeDomain {
			t.Error("IncludeForgeDomain should be true")
		}
	})
}

// -- classifyDomains unit tests --

func TestClassifyDomains(t *testing.T) {
	domains := []ForgeDomain{
		{Attributes: ForgeDomainAttributes{Name: "example.com", Status: "enabled", DomainType: "primary"}},
		{Attributes: ForgeDomainAttributes{Name: "www.example.com", Status: "enabled", DomainType: "alias"}},
		{Attributes: ForgeDomainAttributes{Name: "ws.example.com", Status: "enabled", DomainType: "alias"}},
		{Attributes: ForgeDomainAttributes{Name: "disabled.com", Status: "disabled", DomainType: "primary"}},
	}

	main, reverb := classifyDomains(domains, "ws.example.com")

	if len(main) != 2 {
		t.Errorf("main len = %d, want 2", len(main))
	}
	if len(reverb) != 1 || reverb[0].Attributes.Name != "ws.example.com" {
		t.Errorf("reverb = %v, want [{ws.example.com}]", reverb)
	}
}

func TestClassifyDomainsWildcard(t *testing.T) {
	domains := []ForgeDomain{
		{Attributes: ForgeDomainAttributes{
			Name:                    "example.com",
			Status:                  "enabled",
			AllowWildcardSubdomains: true,
		}},
	}

	main, reverb := classifyDomains(domains, "")

	if len(main) != 1 || main[0].Attributes.Name != "example.com" {
		t.Errorf("main = %v, want [example.com]", main)
	}
	if !main[0].Attributes.AllowWildcardSubdomains {
		t.Error("AllowWildcardSubdomains should be preserved on returned domain")
	}
	if len(reverb) != 0 {
		t.Errorf("reverb = %v, want empty", reverb)
	}
}

func TestClassifyDomainsReverbNoMatch(t *testing.T) {
	// When reverbHost is empty, all enabled domains go to main.
	domains := []ForgeDomain{
		{Attributes: ForgeDomainAttributes{Name: "example.com", Status: "enabled"}},
		{Attributes: ForgeDomainAttributes{Name: "alias.com", Status: "enabled"}},
	}

	main, reverb := classifyDomains(domains, "")

	if len(main) != 2 {
		t.Errorf("main len = %d, want 2", len(main))
	}
	if len(reverb) != 0 {
		t.Errorf("reverb = %v, want empty", reverb)
	}
}

func TestClassifyDomainsSkipsDisabled(t *testing.T) {
	domains := []ForgeDomain{
		{Attributes: ForgeDomainAttributes{Name: "active.com", Status: "enabled"}},
		{Attributes: ForgeDomainAttributes{Name: "inactive.com", Status: "disabled"}},
	}

	main, _ := classifyDomains(domains, "")

	if len(main) != 1 || main[0].Attributes.Name != "active.com" {
		t.Errorf("main = %v, want only active.com", main)
	}
}

// -- domainPriority unit tests --

func TestDomainPriority(t *testing.T) {
	tests := []struct {
		domain string
		want   int
	}{
		{"bounceiq.com", 200},
		{"staging.bounceiq.com", 300},
		{"ws.bounceiq.com", 300},
		{"ws.staging.bounceiq.com", 400},
		{"app.us.staging.bounceiq.com", 500},
	}
	for _, tt := range tests {
		t.Run(tt.domain, func(t *testing.T) {
			if got := domainPriority(tt.domain); got != tt.want {
				t.Errorf("domainPriority(%q) = %d, want %d", tt.domain, got, tt.want)
			}
		})
	}
}

// -- Port parsing --

func TestParsePort(t *testing.T) {
	tests := []struct {
		value    string
		wantPort int
		wantOK   bool
	}{
		{"80", 80, true},
		{"8080", 8080, true},
		{"1", 1, true},
		{"65535", 65535, true},
		{" 8080 ", 8080, true},
		{"0", 0, false},
		{"-1", 0, false},
		{"65536", 0, false},
		{"999999", 0, false},
		{"80x", 0, false},
		{"abc", 0, false},
		{"", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			port, ok := parsePort(tt.value)
			if ok != tt.wantOK {
				t.Errorf("ok = %v, want %v", ok, tt.wantOK)
			}
			if port != tt.wantPort {
				t.Errorf("port = %d, want %d", port, tt.wantPort)
			}
		})
	}
}

// -- Upstream resolution priority --

func TestResolveUpstream(t *testing.T) {
	bothIPs := ForgeServer{Attributes: ForgeServerAttributes{
		Name:             "app01",
		PrivateIPAddress: "10.0.0.1",
		IPAddress:        "203.0.113.1",
	}}
	publicOnly := ForgeServer{Attributes: ForgeServerAttributes{Name: "app01", IPAddress: "203.0.113.1"}}
	noIP := ForgeServer{Attributes: ForgeServerAttributes{Name: "app01"}}

	tests := []struct {
		name     string
		server   ForgeServer
		tag      ServerConfig
		mapping  *ServerMapping
		wantHost string
		wantPort int
	}{
		{
			name:     "tag wins over mapping and auto-detection",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamHost: "172.16.0.1", UpstreamPort: 9000},
			mapping:  &ServerMapping{UpstreamHost: "192.168.0.1", UpstreamPort: 8080},
			wantHost: "172.16.0.1",
			wantPort: 9000,
		},
		{
			name:     "mapping wins over auto-detection",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 80},
			mapping:  &ServerMapping{UpstreamHost: "192.168.0.1", UpstreamPort: 8080},
			wantHost: "192.168.0.1",
			wantPort: 8080,
		},
		{
			name:     "port-only mapping keeps the auto-detected private IP",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 80},
			mapping:  &ServerMapping{ForgeServerName: "app01", UpstreamPort: 8080},
			wantHost: "10.0.0.1",
			wantPort: 8080,
		},
		{
			name:     "empty mapping falls back entirely",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 80},
			mapping:  &ServerMapping{ForgeServerName: "app01"},
			wantHost: "10.0.0.1",
			wantPort: 80,
		},
		{
			name:     "private IP preferred over public",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 80},
			wantHost: "10.0.0.1",
			wantPort: 80,
		},
		{
			name:     "public IP used when there is no private one",
			server:   publicOnly,
			tag:      ServerConfig{UpstreamPort: 80},
			wantHost: "203.0.113.1",
			wantPort: 80,
		},
		{
			name:     "no address at all yields no host",
			server:   noIP,
			tag:      ServerConfig{UpstreamPort: 80},
			wantHost: "",
			wantPort: 80,
		},
		{
			name:     "port tag with no host tag applies to the auto-detected host",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 9090, UpstreamPortSet: true},
			wantHost: "10.0.0.1",
			wantPort: 9090,
		},
		{
			name:     "port tag outranks a mapping host's port",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 9090, UpstreamPortSet: true},
			mapping:  &ServerMapping{UpstreamHost: "192.168.0.1", UpstreamPort: 8080},
			wantHost: "192.168.0.1",
			wantPort: 9090,
		},
		{
			name:     "port tag outranks a port-only mapping",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 9090, UpstreamPortSet: true},
			mapping:  &ServerMapping{ForgeServerName: "app01", UpstreamPort: 8080},
			wantHost: "10.0.0.1",
			wantPort: 9090,
		},
		{
			name:     "explicit port 80 outranks a mapping port",
			server:   bothIPs,
			tag:      ServerConfig{UpstreamPort: 80, UpstreamPortSet: true},
			mapping:  &ServerMapping{UpstreamHost: "192.168.0.1", UpstreamPort: 8080},
			wantHost: "192.168.0.1",
			wantPort: 80,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Provider{}
			host, port := p.resolveUpstream(tt.server, tt.tag, tt.mapping)
			if host != tt.wantHost {
				t.Errorf("host = %q, want %q", host, tt.wantHost)
			}
			if port != tt.wantPort {
				t.Errorf("port = %d, want %d", port, tt.wantPort)
			}
		})
	}
}

func emptyHTTPConfig() *dynamic.Configuration {
	return &dynamic.Configuration{
		HTTP: &dynamic.HTTPConfiguration{
			Routers:     map[string]*dynamic.Router{},
			Services:    map[string]*dynamic.Service{},
			Middlewares: map[string]*dynamic.Middleware{},
		},
	}
}

// TestHTTPRedirectRouterFollowsPublicEntrypoints pins when the -http router is
// emitted. websecure is the public TLS entry point, so a site tagged with only
// that name keeps its redirect. A site tagged with only an internal entry point
// does not, and a site-level redirect with no global middleware still attaches
// forge-https-redirect.
func TestHTTPRedirectRouterFollowsPublicEntrypoints(t *testing.T) {
	const routerName = "forge-1-example.com"

	t.Run("websecure only keeps the redirect", func(t *testing.T) {
		cfg := emptyHTTPConfig()
		createRouter(routerName, "Host(`example.com`)", "svc", siteTagConfig{
			EntryPoints:  []string{httpsEntryPoint},
			HTTPRedirect: true,
		}, true, "cloudflare", 100, cfg, "https-redirect")
		httpRouter := cfg.HTTP.Routers[routerName+"-http"]
		if httpRouter == nil {
			t.Fatal("websecure-only site has no HTTP redirect router")
		}
		if len(httpRouter.EntryPoints) != 1 || httpRouter.EntryPoints[0] != httpEntryPoint {
			t.Errorf("redirect entrypoints = %v", httpRouter.EntryPoints)
		}
		if len(httpRouter.Middlewares) != 1 || httpRouter.Middlewares[0] != "https-redirect" {
			t.Errorf("redirect middlewares = %v", httpRouter.Middlewares)
		}
	})

	t.Run("internal only skips the redirect", func(t *testing.T) {
		cfg := emptyHTTPConfig()
		createRouter(routerName, "Host(`example.com`)", "svc", siteTagConfig{
			EntryPoints:  []string{"internal"},
			HTTPRedirect: true,
		}, true, "cloudflare", 100, cfg, "https-redirect")
		if _, ok := cfg.HTTP.Routers[routerName+"-http"]; ok {
			t.Fatal("internal-only site published an HTTP redirect router")
		}
		if cfg.HTTP.Routers[routerName] == nil {
			t.Fatal("main router was not created")
		}
	})

	t.Run("websecure plus internal keeps the redirect", func(t *testing.T) {
		cfg := emptyHTTPConfig()
		createRouter(routerName, "Host(`example.com`)", "svc", siteTagConfig{
			EntryPoints:  []string{httpsEntryPoint, "internal"},
			HTTPRedirect: true,
		}, true, "cloudflare", 100, cfg, "https-redirect")
		if cfg.HTTP.Routers[routerName+"-http"] == nil {
			t.Fatal("site on websecure lost its HTTP redirect router")
		}
	})

	t.Run("site redirect without a global middleware attaches forge-https-redirect", func(t *testing.T) {
		cfg := emptyHTTPConfig()
		createRouter(routerName, "Host(`example.com`)", "svc", siteTagConfig{
			HTTPRedirect: true,
		}, true, "cloudflare", 100, cfg, "")
		httpRouter := cfg.HTTP.Routers[routerName+"-http"]
		if httpRouter == nil {
			t.Fatal("unset entrypoints dropped the HTTP redirect router")
		}
		if len(httpRouter.Middlewares) != 1 || httpRouter.Middlewares[0] != defaultRedirectMiddleware {
			t.Errorf("middlewares = %v, want [%s]", httpRouter.Middlewares, defaultRedirectMiddleware)
		}
		if cfg.HTTP.Middlewares[defaultRedirectMiddleware] == nil {
			t.Fatal("forge-https-redirect middleware was not defined")
		}
	})
}

// taggedSiteClient serves one server with one installed site carrying the given
// tags, so a test can run a full poll on tags a Forge member chose.
type taggedSiteClient struct {
	tags []string
}

func (c *taggedSiteClient) FetchServers() ([]ForgeServer, error) {
	s := ForgeServer{ID: "1"}
	s.Attributes.Name = "php01"
	s.Attributes.PrivateIPAddress = "10.0.0.1"
	return []ForgeServer{s}, nil
}

// Parameters are named because yaegi panics calling a method whose only
// parameter is unnamed through the ForgeClient interface.
func (c *taggedSiteClient) FetchSites(_ string) ([]ForgeSite, error) {
	site := testSite("10", "app.example.com")
	site.Attributes.Tags = c.tags
	return []ForgeSite{site}, nil
}

func (c *taggedSiteClient) FetchDomains(_, _ string) ([]ForgeDomain, error) {
	return testDomains("app.example.com"), nil
}

func (c *taggedSiteClient) FetchReverbIntegration(_, _ string) (*ForgeReverbIntegration, error) {
	return nil, nil
}

// captureLog redirects pluginLog for the rest of the test and returns its buffer.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	pluginLog.SetOutput(&buf)
	t.Cleanup(func() { pluginLog.SetOutput(os.Stdout) })
	return &buf
}

// pollTaggedSite runs one poll over a site with the given tags.
func pollTaggedSite(t *testing.T, tags []string) *dynamic.Configuration {
	t.Helper()
	config := CreateConfig()
	config.PollInterval = "30s"
	config.DefaultCertResolver = "cloudflare"
	config.DefaultSitesEnabled = true
	p, err := NewProviderWithClient(config, &taggedSiteClient{tags: tags})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := p.GenerateConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Site tags are written by any Forge member who can edit one site, and the
// plugin log goes to Traefik's stdout with no prefix. A control character in a
// traefik:entrypoints value must neither start a log line of its own nor reach
// a router, where Traefik would report the name back in its own log.
func TestEntrypointTagCannotForgeLogLines(t *testing.T) {
	const forged = "forge: error generating configuration (keeping previous config): forged"

	for _, sep := range []string{"\n", "\r", "\u2028", "\x1b[2K"} {
		t.Run(strconv.Quote(sep), func(t *testing.T) {
			buf := captureLog(t)
			cfg := pollTaggedSite(t, []string{
				"traefik:tls=true",
				"traefik:http-redirect=true",
				"traefik:entrypoints=internal" + sep + forged,
			})

			for _, line := range strings.Split(buf.String(), "\n") {
				if strings.HasPrefix(line, forged) || strings.HasPrefix(line, "\r"+forged) {
					t.Fatalf("tag value started its own log line %q; log:\n%s", line, buf.String())
				}
			}
			if strings.Contains(buf.String(), sep+forged) {
				t.Fatalf("log contains the raw tag value; log:\n%s", buf.String())
			}
			for name, r := range cfg.HTTP.Routers {
				for _, ep := range r.EntryPoints {
					if strings.IndexFunc(ep, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) >= 0 {
						t.Errorf("router %s carries entrypoint %q", name, ep)
					}
				}
			}
		})
	}
}

// A site whose entrypoints tag names only invalid entries must not fall back to
// the default public entrypoints: the tag asked for something narrower.
func TestInvalidEntrypointTagDoesNotPublishSite(t *testing.T) {
	captureLog(t)

	cfg := pollTaggedSite(t, []string{"traefik:entrypoints=internal\nadmin"})
	if len(cfg.HTTP.Routers) != 0 {
		t.Fatalf("site with only invalid entrypoints was routed: %v", cfg.HTTP.Routers)
	}

	cfg = pollTaggedSite(t, []string{"traefik:entrypoints=internal,bad\tname"})
	r := cfg.HTTP.Routers["forge-10-app.example.com"]
	if r == nil {
		t.Fatal("valid entrypoint alongside an invalid one lost the router")
	}
	if len(r.EntryPoints) != 1 || r.EntryPoints[0] != "internal" {
		t.Errorf("EntryPoints = %q, want [internal]", r.EntryPoints)
	}
}

// -- Lifecycle --

// Stop must be safe to call at any point in the lifecycle: after Provide, twice
// in a row, and on a provider that never started.
func TestStopIsSafeAndIdempotent(t *testing.T) {
	p, err := NewProviderWithClient(&Config{PollInterval: "30s"}, stubClient{})
	if err != nil {
		t.Fatal(err)
	}

	cfgChan := make(chan json.Marshaler) // deliberately never drained
	if err := p.Provide(cfgChan); err != nil {
		t.Fatal(err)
	}
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	// Stop must be idempotent, and safe on a provider that never ran.
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := (&Provider{}).Stop(); err != nil {
		t.Fatal(err)
	}
}

type stubClient struct{}

func (stubClient) FetchServers() ([]ForgeServer, error)               { return nil, nil }
func (stubClient) FetchSites(string) ([]ForgeSite, error)             { return nil, nil }
func (stubClient) FetchDomains(string, string) ([]ForgeDomain, error) { return nil, nil }
func (stubClient) FetchReverbIntegration(string, string) (*ForgeReverbIntegration, error) {
	return nil, nil
}
