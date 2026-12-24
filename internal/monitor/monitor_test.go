package monitor

import (
	"context"
	"testing"
)

func TestDockerInspectorParsesStats(t *testing.T) {
	inspector := &DockerInspector{Exec: func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"CPUPerc":"12.50%","MemUsage":"32MiB / 512MiB"}`), nil
	}}
	sample, err := inspector.Stats(context.Background(), "container-1")
	if err != nil {
		t.Fatal(err)
	}
	if sample.CPUPercent != 12.5 || sample.MemoryBytes != 32*1024*1024 || sample.MemoryLimitBytes != 512*1024*1024 {
		t.Fatalf("unexpected sample: %+v", sample)
	}
}

func TestParseBytes(t *testing.T) {
	value, err := parseBytes("1.5MiB")
	if err != nil || value != 1572864 {
		t.Fatalf("unexpected parsed bytes: %d %v", value, err)
	}
}
