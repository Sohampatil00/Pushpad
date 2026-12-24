package store

import (
	"strings"
	"testing"
)

func TestMakeSlug(t *testing.T) {
	for input, expected := range map[string]string{"Demo App": "demo-app", "  portfolio_api  ": "portfolio-api", "hello---world": "hello-world"} {
		if got := makeSlug(input); got != expected {
			t.Errorf("makeSlug(%q) = %q, want %q", input, got, expected)
		}
	}
}

func TestProjectAndDeploymentOwnership(t *testing.T) {
	s := New()
	p, err := s.CreateProject(nil, "user-1", "pushpad.local", "demo-app", 1, "soham/demo-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetProject(nil, "user-2", p.ID); !errorsIsNotFound(err) {
		t.Fatal("project crossed owner boundary")
	}
	if _, err := s.CreateDeployment(nil, "user-1", p.ID, strings.Repeat("a", 40), "delivery-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateDeployment(nil, "user-1", p.ID, strings.Repeat("a", 40), "delivery-1"); err == nil {
		t.Fatal("duplicate delivery was accepted")
	}
}

func errorsIsNotFound(err error) bool { return err == ErrNotFound }
