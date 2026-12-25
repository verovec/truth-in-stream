// Command claude-bridge lets the backend's LLM stages run on the operator's own
// Claude subscription. It runs on the machine where Claude Code is signed in and
// answers the backend's Anthropic API calls and web searches through the claude CLI.
// It listens on the loopback interface only, so no other machine can reach it.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/verovec/truth-in-stream/backend/internal/claudebridge"
	"github.com/verovec/truth-in-stream/backend/internal/config"
)

const (
	readTimeout = 10 * time.Second
	// writeTimeout leaves room for the slowest answer, a web search.
	writeTimeout = claudebridge.SearchTimeout + 30*time.Second
	idleTimeout  = 2 * time.Minute
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, logger)
	stop()
	if err != nil {
		logger.ErrorContext(ctx, "claude bridge stopped", slog.Any("err", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadClaudeBridge()
	if err != nil {
		return err
	}
	claude, err := findClaude(cfg.MaxPlanUse)
	if err != nil {
		return err
	}
	server := newServer(cfg.Port, claudebridge.NewHandler(claude, claudebridge.NewWebSearch(claude), cfg.Token, logger))
	logger.InfoContext(ctx, "claude bridge listening", slog.String("address", server.Addr))
	return serveUntilDone(ctx, server)
}

// newServer returns a server that only this machine can reach.
func newServer(port int, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		Handler:           handler,
		ReadHeaderTimeout: readTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// findClaude locates the CLI and gives it an empty folder to run in, outside the
// temporary folder that macOS cleans up.
func findClaude(maxPlanUse float64) (*claudebridge.Claude, error) {
	binary, err := exec.LookPath("claude")
	if err != nil {
		return nil, fmt.Errorf("finding Claude Code: %w", err)
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("finding the cache folder: %w", err)
	}
	emptyDir := filepath.Join(cacheDir, "truth-in-stream-claude-bridge")
	if err := os.MkdirAll(emptyDir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the CLI's working folder: %w", err)
	}
	return claudebridge.NewClaude(binary, emptyDir, maxPlanUse), nil
}

// serveUntilDone serves until ctx ends, which also stops the running calls.
func serveUntilDone(ctx context.Context, server *http.Server) error {
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	stopped := make(chan error, 1)
	go func() { stopped <- server.ListenAndServe() }()

	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		return server.Shutdown(context.WithoutCancel(ctx))
	}
}
