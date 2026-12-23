package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/config"
)

// runHealthcheck probes the local /api/v1/health endpoint and exits 0 if the
// instance is serving and its database is reachable, 1 otherwise.
//
// This exists so the distroless runtime image can carry a Docker HEALTHCHECK.
// That image has no shell and no curl, so the conventional
// `CMD curl -f .../health` is unrunnable — but the app's own binary is
// already in the image and can be invoked in exec form.
//
// The host and port come from the same config file the server reads, so the
// probe cannot drift from where the server actually listens. A config that fails
// to load is reported unhealthy: the server could not have started either.
func runHealthcheck(configPath string) {
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck: config: %v\n", err)
		os.Exit(1)
	}

	url := "http://" + net.JoinHostPort(cfg.Server.ProbeHost(), cfg.Server.Port) + "/api/v1/health"
	client := &http.Client{Timeout: 3 * time.Second}

	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck: %v\n", err)
		os.Exit(1)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			fmt.Fprintf(os.Stderr, "healthcheck: close body: %v\n", cerr)
		}
	}()

	// The endpoint returns 503 when the database is unreachable, so the
	// status line alone is enough. Read the body for the failure message.
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		fmt.Fprintf(os.Stderr, "healthcheck: %s: %s %s\n", url, resp.Status, body)
		os.Exit(1)
	}

	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 512)); err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck: drain body: %v\n", err)
	}
	os.Exit(0)
}
