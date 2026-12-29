package integration

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/httpapi"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

// Keep this burst within the per-client quota. No rate-limit bypass is needed.
func TestProjectListBurst(t *testing.T) {
	repo := store.New()
	for i := 1; i <= 20; i++ {
		name := fmt.Sprintf("demo-%d", i)
		if _, err := repo.CreateProject(t.Context(), "owner", "pushpad.local", name, int64(i), "example/"+name, "main", "/"); err != nil {
			t.Fatal(err)
		}
	}
	s := &httpapi.Server{Store: repo, OwnerID: "owner", BaseDomain: "pushpad.local"}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 5 * time.Second
	samples := make(chan time.Duration, 100)
	for range 10 {
		go func() {
			for range 10 {
				start := time.Now()
				res, err := client.Get(srv.URL + "/api/v1/projects")
				if err != nil {
					t.Error(err)
				} else {
					_, err = io.Copy(io.Discard, res.Body)
					res.Body.Close()
					if err != nil || res.StatusCode != http.StatusOK {
						t.Errorf("project list: %d, %v", res.StatusCode, err)
					}
				}
				samples <- time.Since(start)
			}
		}()
	}
	var times []time.Duration
	for range 100 {
		times = append(times, <-samples)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	t.Logf("100 requests, concurrency 10, 20 projects: p50=%v p95=%v max=%v", times[49], times[94], times[99])
	if times[94] > 500*time.Millisecond {
		t.Error("loopback p95 exceeded 500ms")
	}
}
