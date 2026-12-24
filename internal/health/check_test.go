package health

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestCheckAcceptsHealthyEndpoint(t *testing.T) {
	checker := Checker{Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})}, Interval: time.Millisecond}
	if err := checker.Check(context.Background(), 8080, "/", time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRejectsUnhealthyEndpoint(t *testing.T) {
	checker := Checker{Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})}, Interval: time.Millisecond}
	if err := checker.Check(context.Background(), 8080, "/", 10*time.Millisecond); err == nil {
		t.Fatal("expected health check failure")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
