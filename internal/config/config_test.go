package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("BUILD_TIMEOUT_SECONDS", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != "127.0.0.1:8080" || c.BuildTimeoutSeconds != 900 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadRejectsInvalidAddress(t *testing.T) {
	t.Setenv("HTTP_ADDR", "localhost")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid HTTP_ADDR error")
	}
}

func TestScanConfiguration(t *testing.T) {
	t.Setenv("RUNTIME", "docker")
	t.Setenv("IMAGE_SCAN", "trivy")
	if c, err := Load(); err != nil || c.ImageScan != "trivy" {
		t.Fatal(err)
	}
	t.Setenv("IMAGE_SCAN", "typo")
	if _, err := Load(); err == nil {
		t.Fatal("silent scan bypass")
	}
	t.Setenv("IMAGE_SCAN", "trivy")
	t.Setenv("RUNTIME", "kubernetes")
	t.Setenv("KUBERNETES_REGISTRY", "registry.example.com")
	if _, err := Load(); err == nil {
		t.Fatal("unsupported scan runtime")
	}
}
