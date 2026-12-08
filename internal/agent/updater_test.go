package agent

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSelfUpdateToPathSuccess(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "gomesh-agent")
	if err := os.WriteFile(target, []byte("old-binary-v0.1.9"), 0755); err != nil {
		t.Fatalf("failed writing initial binary: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("new-binary-v0.2.0"))
	}))
	defer srv.Close()

	if err := SelfUpdateToPath(srv.URL+"/bin/gomesh-agent", target); err != nil {
		t.Fatalf("SelfUpdateToPath failed: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("failed reading updated binary: %v", err)
	}
	if string(got) != "new-binary-v0.2.0" {
		t.Errorf("expected updated binary content, got %q", string(got))
	}

	oldGot, err := os.ReadFile(target + ".old")
	if err != nil {
		t.Fatalf("expected .old backup file: %v", err)
	}
	if string(oldGot) != "old-binary-v0.1.9" {
		t.Errorf("expected old backup content, got %q", string(oldGot))
	}
}

func TestSelfUpdateToPathServerErrorKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "gomesh-agent")
	if err := os.WriteFile(target, []byte("stable-binary"), 0755); err != nil {
		t.Fatalf("failed writing initial binary: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if err := SelfUpdateToPath(srv.URL+"/bin/gomesh-agent", target); err == nil {
		t.Fatalf("expected error on HTTP 500, got nil")
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("failed reading original binary: %v", err)
	}
	if string(got) != "stable-binary" {
		t.Errorf("expected original binary intact, got %q", string(got))
	}
	if _, err := os.Stat(target + ".new"); !os.IsNotExist(err) {
		t.Errorf("expected temp .new file to be cleaned up")
	}
}
