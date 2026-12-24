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
