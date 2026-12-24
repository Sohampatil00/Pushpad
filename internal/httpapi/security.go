package httpapi

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

type rateWindow struct {
	started time.Time
	count   int
}

type RateLimiter struct {
	mu     sync.Mutex
	window time.Duration
	limit  int
	items  map[string]rateWindow
}

func NewRateLimiter(window time.Duration, limit int) *RateLimiter {
	return &RateLimiter{window: window, limit: limit, items: make(map[string]rateWindow)}
}

func (l *RateLimiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	item := l.items[key]
	if item.started.IsZero() || now.Sub(item.started) >= l.window {
		item = rateWindow{started: now}
	}
	item.count++
	l.items[key] = item
	return item.count <= l.limit
}

func clientKey(r *http.Request) string {
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); forwarded != "" {
		return forwarded
	}
	host := r.RemoteAddr
	if index := strings.LastIndex(host, ":"); index > 0 {
		host = host[:index]
	}
	return host
}

func rateLimited(next http.Handler) http.Handler {
	limiter := NewRateLimiter(time.Minute, 120)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		group := ""
		switch {
		case strings.HasPrefix(r.URL.Path, "/auth/github"):
			group = "oauth"
		case strings.HasPrefix(r.URL.Path, "/webhooks/github/"):
			group = "webhook"
		case strings.HasPrefix(r.URL.Path, "/api/v1/deployments") || strings.HasPrefix(r.URL.Path, "/api/v1/projects"):
			group = "api"
		}
		if group != "" && !limiter.Allow(group+":"+clientKey(r)) {
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "request rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func csrfProtected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
			if _, err := r.Cookie("pushpad_session"); err == nil && !strings.HasPrefix(r.URL.Path, "/webhooks/") && !strings.HasPrefix(r.URL.Path, "/auth/") {
				cookie, cookieErr := r.Cookie("pushpad_csrf")
				if cookieErr != nil || cookie.Value == "" || cookie.Value != r.Header.Get("X-CSRF-Token") {
					writeError(w, http.StatusForbidden, "CSRF_FAILED", "CSRF token is missing or invalid")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
