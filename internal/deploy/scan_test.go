package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Sohampatil00/Pushpad/internal/runner"
)

func TestScanBlocksStartIncludingRollback(t *testing.T) {
	id := "sha256:" + strings.Repeat("b", 64)
	scanned := false
	runtime := &runner.Docker{ScanImages: true, Exec: func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "docker" && args[0] == "image" {
			return []byte(id), nil
		}
		if name != "trivy" || args[len(args)-1] != id || !strings.Contains(strings.Join(args, " "), "--severity CRITICAL --exit-code 1") {
			t.Fatalf("unexpected command %s %v", name, args)
		}
		scanned = true
		return []byte("sensitive"), errors.New("sensitive")
	}}
	var logs strings.Builder
	_, err := Execute(t.Context(), Request{Reuse: true, ImageRef: id}, nil, runtime, nil, &logs)
	if err == nil || !scanned || !strings.Contains(logs.String(), "blocked") || strings.Contains(logs.String()+err.Error(), "sensitive") {
		t.Fatal("scan gate failed")
	}
}
