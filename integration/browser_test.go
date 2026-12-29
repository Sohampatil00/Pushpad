//go:build browser

package integration

import (
	"context"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/httpapi"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

func TestDashboardBrowser(t *testing.T) {
	s := &httpapi.Server{Store: store.New(), OwnerID: "local-user", BaseDomain: "pushpad.local"}
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "node", "dashboard.cjs", server.URL).CombinedOutput()
	if err != nil {
		t.Fatalf("dashboard failed: %v\n%s", err, out)
	}
}
