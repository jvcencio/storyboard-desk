package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"m31labs.dev/gosx/env"
)

func loadHostedEnv(dirs ...string) error {
	mode := env.Mode()
	for _, dir := range dirs {
		if trimmed := strings.TrimSpace(dir); trimmed != "" {
			if err := env.LoadDir(trimmed, mode); err != nil {
				return err
			}
		}
	}
	return nil
}

func startHostedSite(data string, initialize bool, hostAddr, publicOrigin, sessionSecret string) error {
	if err := loadHostedEnv(".", data); err != nil {
		return err
	}
	if _, err := editorManifest(); err != nil {
		return err
	}
	addr := strings.TrimSpace(hostAddr)
	if addr == "" {
		addr = "127.0.0.1:4492"
	}
	store, err := OpenProjectStore(data, initialize)
	if err != nil {
		return err
	}
	defer store.Close()

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()

	var origin *url.URL
	if strings.TrimSpace(publicOrigin) != "" {
		origin, err = parseHostedOrigin(publicOrigin)
		if err != nil {
			return err
		}
	} else {
		host, _, splitErr := net.SplitHostPort(listener.Addr().String())
		if splitErr != nil || !isLoopbackHost(host) {
			return fmt.Errorf("-public-origin with an HTTPS origin is required when listening on non-loopback address %q", addr)
		}
		origin = &url.URL{Scheme: "http", Host: listener.Addr().String()}
	}

	secret := strings.TrimSpace(sessionSecret)
	if secret == "" {
		secret = strings.TrimSpace(os.Getenv("STORYBOARD_SESSION_SECRET"))
	}
	site, err := newHostedSite(hostedSiteOptions{
		Store:         store,
		Origin:        origin,
		SessionSecret: secret,
		HostToken:     os.Getenv("STORYBOARD_HOST_TOKEN"),
		EditorInvite:  os.Getenv("STORYBOARD_EDITOR_INVITE"),
		ViewerInvite:  os.Getenv("STORYBOARD_VIEWER_INVITE"),
		MCPToken:      os.Getenv("STORYBOARD_MCP_TOKEN"),
		GoogleOAuth:   hostedGoogleOAuthFromEnv(os.Getenv),
	})
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = site.Close(ctx)
	}()

	srv := &http.Server{
		Handler:           site,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fmt.Printf("Storyboard Desk Hosted Site: %s/\n", origin)
	fmt.Printf("Listening on: %s\n", listener.Addr())
	fmt.Printf("Owner invite (host):   %s\n", site.hostToken)
	fmt.Printf("Editor invite:         %s\n", site.editorInvite)
	fmt.Printf("Viewer invite:         %s\n", site.viewerInvite)
	fmt.Printf("MCP endpoint:          %s/mcp (Bearer token: %s)\n", origin, site.mcpToken)
	if site.oauth != nil {
		fmt.Printf("Google OAuth sign-in:  %s%s\n", origin, hostedGoogleBeginPath)
		fmt.Printf("Google OAuth callback: %s\n", site.googleRedirect)
	}

	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err = <-served:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
