// Command skillpath serves a local learning-path planner.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aliforever/skillpath/internal/advisor"
	"github.com/aliforever/skillpath/internal/claudecli"
	"github.com/aliforever/skillpath/internal/learning"
	"github.com/aliforever/skillpath/internal/store"
	"github.com/aliforever/skillpath/internal/web"
)

const shutdownGrace = 5 * time.Second

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "skillpath:", err)
		os.Exit(1)
	}
}

type config struct {
	listen         string
	db             string
	advisor        string
	claudeBin      string
	model          string
	advisorTimeout time.Duration
	demoFault      string
}

func parseFlags(args []string, stderr io.Writer) (config, error) {
	var cfg config
	fs := flag.NewFlagSet("skillpath", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cfg.listen, "listen", "127.0.0.1:8080", "address the web UI listens on")
	fs.StringVar(&cfg.db, "db", "skillpath.db", "path of the SQLite database file")
	fs.StringVar(&cfg.advisor, "advisor", "claude", "who gives advice: claude (the local claude CLI) or off (built-in exercises only)")
	fs.StringVar(&cfg.claudeBin, "claude-bin", "claude", "name or path of the claude executable")
	fs.StringVar(&cfg.model, "model", "haiku", "model the advisor asks")
	fs.DurationVar(&cfg.advisorTimeout, "advisor-timeout", 20*time.Second, "how long the advisor may take before the built-in exercise is shown")
	fs.StringVar(&cfg.demoFault, "demo-fault", "", "make one advisor call fail, as call:kind, for example 2:timeout")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return cfg, nil
}

// maxAdvisorTimeout keeps the wait for the model within what a learner
// would sit through, and the server's write timeout within range.
const maxAdvisorTimeout = 5 * time.Minute

// newAdvisor builds the advisor the flags ask for.
func newAdvisor(cfg config, logger *slog.Logger) (*advisor.Service, error) {
	fault, err := advisor.ParseFault(cfg.demoFault)
	if err != nil {
		return nil, fmt.Errorf("-demo-fault: %w", err)
	}
	if cfg.advisorTimeout <= 0 || cfg.advisorTimeout > maxAdvisorTimeout {
		return nil, fmt.Errorf("-advisor-timeout must be positive and at most %v", maxAdvisorTimeout)
	}

	var model advisor.Proposer
	switch cfg.advisor {
	case "claude":
		model = advisor.WithFault(
			advisor.NewClaude(&claudecli.Client{Bin: cfg.claudeBin, Model: cfg.model}),
			fault,
		)
	case "off":
		// A nil model is the advisor's "switched off" state.
	default:
		return nil, fmt.Errorf("-advisor must be claude or off, not %q", cfg.advisor)
	}
	return advisor.New(model, cfg.advisorTimeout, logger), nil
}

func run(ctx context.Context, args []string, stderr io.Writer) (err error) {
	cfg, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewTextHandler(stderr, nil))

	lib, err := learning.Default()
	if err != nil {
		return fmt.Errorf("load library: %w", err)
	}
	adv, err := newAdvisor(cfg, logger)
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.db, lib)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, st.Close()) }()

	site, err := web.New(st, lib, adv, logger)
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.listen, err)
	}
	srv := &http.Server{
		Handler:           site.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// An advisor request holds its response until the model answers
		// or times out, so the write deadline has to outlast that.
		WriteTimeout: cfg.advisorTimeout + 15*time.Second,
		IdleTimeout:  2 * time.Minute,
		// Requests are cancelled when the server is told to stop, which
		// also ends a model call in flight.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	logger.Info("listening", "url", "http://"+ln.Addr().String(), "advisor", cfg.advisor, "db", cfg.db)

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	// The parent context is already cancelled here, so shutdown needs its
	// own deadline.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	logger.Info("stopped")
	return nil
}
