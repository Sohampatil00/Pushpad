package health

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Checker struct {
	Client   *http.Client
	Interval time.Duration
	Host     string
}

func (c Checker) Check(ctx context.Context, port int, path string, timeout time.Duration) error {
	return c.CheckHost(ctx, c.Host, port, path, timeout)
}

func (c Checker) CheckHost(ctx context.Context, host string, port int, path string, timeout time.Duration) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid health-check port")
	}
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("health path must start with /")
	}
	if timeout <= 0 {
		return fmt.Errorf("health-check timeout must be positive")
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if host == "" {
		host = "127.0.0.1"
	}
	interval := c.Interval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	url := "http://" + host + ":" + strconv.Itoa(port) + path
	var lastErr error
	for {
		req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(req)
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode >= 200 && response.StatusCode < 400 {
				return nil
			}
			lastErr = fmt.Errorf("health endpoint returned HTTP %d", response.StatusCode)
		} else {
			lastErr = err
		}
		select {
		case <-checkCtx.Done():
			return fmt.Errorf("health check failed: %w (last error: %v)", checkCtx.Err(), lastErr)
		case <-time.After(interval):
		}
	}
}
