package config

import (
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/security"
)

func TestLoadDefaultsSecurityModeToProduction(t *testing.T) {
	t.Setenv("SECURITY_MODE", "")
	t.Setenv("KUBERNETES_API_URL", "")
	t.Setenv("KUBERNETES_SERVICE_HOST", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.SecurityMode != security.ModeProduction {
		t.Fatalf("SecurityMode = %q, want production", cfg.SecurityMode)
	}
}

func TestLoadAcceptsExplicitDevelopmentSecurityMode(t *testing.T) {
	t.Setenv("SECURITY_MODE", "development")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.SecurityMode != security.ModeDevelopment {
		t.Fatalf("SecurityMode = %q, want development", cfg.SecurityMode)
	}
}

func TestLoadRejectsUnsupportedSecurityMode(t *testing.T) {
	t.Setenv("SECURITY_MODE", "permissive")
	if _, err := Load(); err == nil {
		t.Fatal("expected unsupported SECURITY_MODE rejection")
	}
}

func TestAPIDocsEnabledConfiguration(t *testing.T) {
	for _, tc := range []struct {
		value   string
		enabled bool
		invalid bool
	}{
		{"", true, false}, {"true", true, false}, {"false", false, false}, {" FALSE ", false, false}, {"flase", false, true}, {"0", false, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("SECURITY_MODE", "development")
			t.Setenv("API_DOCS_ENABLED", tc.value)
			cfg, err := Load()
			if (err != nil) != tc.invalid || (!tc.invalid && cfg.APIDocsEnabled != tc.enabled) {
				t.Fatalf("value %q: enabled=%t error=%v", tc.value, cfg.APIDocsEnabled, err)
			}
		})
	}
}
