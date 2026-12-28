package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// KubernetesInspector reads readiness from the workload and usage from metrics-server.
type KubernetesInspector struct {
	Namespace string
	Exec      func(context.Context, string, ...string) ([]byte, error)
}

func NewKubernetesInspector(namespace string) *KubernetesInspector {
	return &KubernetesInspector{Namespace: namespace, Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}}
}

func (k *KubernetesInspector) Stats(ctx context.Context, name string) (Sample, error) {
	out, err := k.Exec(ctx, "kubectl", "get", "deployment", name, "-n", k.Namespace, "-o", "json")
	if err != nil {
		return Sample{}, err
	}
	var deployment struct {
		Status struct {
			AvailableReplicas int `json:"availableReplicas"`
		} `json:"status"`
		Metadata struct {
			Created time.Time `json:"creationTimestamp"`
		} `json:"metadata"`
		Spec struct {
			Template struct {
				Spec struct {
					Containers []struct {
						Resources struct {
							Limits map[string]string `json:"limits"`
						} `json:"resources"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(out, &deployment); err != nil {
		return Sample{}, err
	}
	if deployment.Status.AvailableReplicas < 1 {
		return Sample{}, fmt.Errorf("deployment is not available")
	}
	sample := Sample{}
	if !deployment.Metadata.Created.IsZero() {
		sample.UptimeSeconds = int64(time.Since(deployment.Metadata.Created).Seconds())
	}
	var cpuLimit float64
	if len(deployment.Spec.Template.Spec.Containers) > 0 {
		limits := deployment.Spec.Template.Spec.Containers[0].Resources.Limits
		sample.MemoryLimitBytes, _ = parseBytes(limits["memory"] + "B")
		cpuLimit, _ = cpuCores(limits["cpu"])
	}
	out, err = k.Exec(ctx, "kubectl", "top", "pods", "-n", k.Namespace, "-l", "app.kubernetes.io/name="+name, "--no-headers")
	if err != nil {
		return sample, nil
	} // readiness is independent of optional metrics-server
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		cpu, _ := cpuCores(fields[1])
		if cpuLimit > 0 {
			sample.CPUPercent += cpu / cpuLimit * 100
		}
		memory, _ := parseBytes(fields[2] + "B")
		sample.MemoryBytes += memory
	}
	return sample, nil
}

func cpuCores(value string) (float64, error) {
	if strings.HasSuffix(value, "m") {
		n, e := strconv.ParseFloat(strings.TrimSuffix(value, "m"), 64)
		return n / 1000, e
	}
	return strconv.ParseFloat(value, 64)
}
