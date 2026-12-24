package github

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestVerifyWebhookSignature(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","after":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`)
	mac := hmac.New(sha256.New, []byte("secret"))
	_, _ = mac.Write(body)
	header := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !VerifyWebhookSignature("secret", body, header) {
		t.Fatal("valid signature was rejected")
	}
	if VerifyWebhookSignature("wrong", body, header) {
		t.Fatal("invalid signature was accepted")
	}
}

func TestBranchFromRef(t *testing.T) {
	if got := BranchFromRef("refs/heads/main"); got != "main" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(BranchFromRef("refs/tags/v1"), "refs/tags") {
		t.Fatal("non-branch ref was unexpectedly rewritten")
	}
}
