package deployments

import "testing"

func TestNormalDeploymentLifecycle(t *testing.T) {
	status := Queued
	for _, next := range []Status{Building, Starting, HealthChecking, Healthy, Promoted} {
		var err error
		status, err = Transition(status, next)
		if err != nil {
			t.Fatal(err)
		}
	}
	if status != Promoted {
		t.Fatalf("expected promoted, got %s", status)
	}
}

func TestInvalidDeploymentTransition(t *testing.T) {
	if _, err := Transition(Failed, Promoted); err == nil {
		t.Fatal("expected invalid transition error")
	}
}
