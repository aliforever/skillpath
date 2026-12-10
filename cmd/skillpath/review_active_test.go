package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const codexChildMarker = "SKILLPATH_CODEX_SHUTDOWN_TEST"

func init() {
	if marker := os.Getenv(codexChildMarker); marker != "" {
		if err := os.WriteFile(marker, []byte("started"), 0600); err != nil {
			os.Exit(91)
		}
		time.Sleep(30 * time.Second)
		os.Exit(92)
	}
}

type codexAddress chan string

func (a codexAddress) Write(p []byte) (int, error) {
	if _, tail, ok := strings.Cut(string(p), "msg=listening url="); ok {
		addr, _, _ := strings.Cut(tail, " ")
		a <- addr
	}
	return len(p), nil
}
func TestReviewShutdownWithActiveCLI(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "started")
	t.Setenv(codexChildMarker, marker)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	addr := make(codexAddress, 1)
	exited := make(chan error, 1)
	go func() {
		exited <- run(ctx, []string{"-listen=127.0.0.1:0", "-db", filepath.Join(dir, "active.db"), "-claude-bin", exe, "-advisor-timeout=1m"}, addr)
	}()
	var base string
	select {
	case base = <-addr:
	case err := <-exited:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("startup timeout")
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.PostForm(base+"/demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 303 {
		t.Fatal(resp.Status)
	}
	requestDone := make(chan error, 1)
	go func() {
		resp, err := client.PostForm(base+"/profiles/1/advice", url.Values{"message": {"test"}})
		if err == nil {
			resp.Body.Close()
		}
		requestDone <- err
	}()
	until := time.Now().Add(4 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-requestDone:
			t.Fatal(fmt.Errorf("request ended before fake started: %v", err))
		default:
		}
		if time.Now().After(until) {
			t.Fatal("fake failed to start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(shutdownGrace + time.Second):
		t.Fatal("shutdown missed grace period")
	}
	select {
	case <-requestDone:
	case <-time.After(time.Second):
		t.Fatal("HTTP request still outstanding")
	}
}
