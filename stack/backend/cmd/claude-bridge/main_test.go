package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/claudebridge"
)

// installClaude puts a program named claude alone on the PATH, in a home of its own.
func installClaude(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", "")
}

func TestRunServesTheBridgeUntilTheContextEnds(t *testing.T) {
	installClaude(t)
	port := freePort(t)
	t.Setenv("CLAUDE_BRIDGE_TOKEN", "secret")
	t.Setenv("CLAUDE_BRIDGE_PORT", strconv.Itoa(port))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- run(ctx, slog.New(slog.DiscardHandler)) }()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	waitUntilUp(t, address)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+address+"/v1/messages", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Errorf("status without the token = %d, want %d", response.StatusCode, http.StatusUnauthorized)
	}
	stop()
	if err := <-stopped; err != nil {
		t.Errorf("clean stop returned %v", err)
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "truth-in-stream-claude-bridge")); err != nil {
		t.Errorf("the CLI has no folder to run in: %v", err)
	}
}

func TestRunNeedsClaudeCode(t *testing.T) {
	t.Setenv("CLAUDE_BRIDGE_TOKEN", "secret")
	t.Setenv("PATH", t.TempDir())
	if err := run(t.Context(), slog.New(slog.DiscardHandler)); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("error = %v, want claude not found", err)
	}
}

func TestNewServerLeavesTimeForASearch(t *testing.T) {
	if timeout := newServer(8787, nil).WriteTimeout; timeout <= claudebridge.SearchTimeout {
		t.Errorf("write timeout = %s, want more than a search's %s", timeout, claudebridge.SearchTimeout)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port
}

// waitUntilUp returns once the server accepts connections.
func waitUntilUp(t *testing.T, address string) {
	t.Helper()
	var dialer net.Dialer
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		connection, err := dialer.DialContext(t.Context(), "tcp", address)
		if err == nil {
			_ = connection.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing listens on %s", address)
}

func TestServeUntilDoneStopsWithTheContextAndItsCalls(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	received := make(chan struct{})
	server := newServer(freePort(t), http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(received)
		<-r.Context().Done()
	}))
	stopped := make(chan error, 1)
	go func() { stopped <- serveUntilDone(ctx, server) }()
	waitUntilUp(t, server.Addr)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+server.Addr, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		if response, err := http.DefaultClient.Do(request); err == nil {
			_ = response.Body.Close()
		}
	}()

	<-received
	stop()
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("clean stop returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("still serving after the context ended")
	}
}

func TestNewServerIsReachableFromThisMachineOnly(t *testing.T) {
	host, port, err := net.SplitHostPort(newServer(8787, nil).Addr)
	if err != nil {
		t.Fatal(err)
	}
	if !net.ParseIP(host).IsLoopback() || port != "8787" {
		t.Errorf("address = %s:%s, want port 8787 of the loopback interface", host, port)
	}
}

func TestServeUntilDoneReportsAnUnusableAddress(t *testing.T) {
	server := &http.Server{Addr: "127.0.0.1:not-a-port", ReadHeaderTimeout: time.Second}
	if err := serveUntilDone(t.Context(), server); err == nil {
		t.Error("want the listen error")
	}
}
