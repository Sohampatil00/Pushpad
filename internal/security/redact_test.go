package security

import (
	"bytes"
	"testing"
)

func TestRedactingWriterRemovesCredentials(t *testing.T) {
	var output bytes.Buffer
	writer := RedactingWriter{Destination: &output}
	data := []byte("Authorization: Bearer ghp_secret123 password=topsecret github_pat_abc\n")
	n, err := writer.Write(data)
	if err != nil || n != len(data) {
		t.Fatalf("writer contract: %d %v", n, err)
	}
	if bytes.Contains(output.Bytes(), []byte("ghp_secret123")) || bytes.Contains(output.Bytes(), []byte("topsecret")) || bytes.Contains(output.Bytes(), []byte("github_pat_abc")) {
		t.Fatalf("secret was not redacted: %q", output.String())
	}
}
