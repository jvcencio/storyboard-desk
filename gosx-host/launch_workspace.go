package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"m31labs.dev/gosx/desktop"
)

func serveWorkspace(store *ProjectStore, port int, open, native bool, label string) error {
	if _, err := editorManifest(); err != nil {
		return err
	}
	if _, err := store.State(); err != nil {
		return err
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer listener.Close()
	target := "http://" + listener.Addr().String() + "/"
	fmt.Printf("%s: %s\n", label, target)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	rt, rtErr := openDesktopRuntime(store.path)
	if rtErr != nil {
		fmt.Fprintf(os.Stderr, "Desktop diagnostics unavailable: %v\n", rtErr)
	} else {
		defer rt.Close()
		if rt.Logger != nil {
			rt.Logger.Info("workspace starting", "label", label, "url", target, "native", native)
		}
	}
	if os.Getenv("STORYBOARD_CLOUD_POLL") == "1" {
		if cloud, err := store.Cloud(); err == nil {
			var logger = rt.loggerOrNil()
			_, _ = cloud.StartVideoPoller(CloudPollerOptions{
				Logger: logger,
				OnPoll: func(_ string, _ ProjectDocument, _ error) {
					rt.RecordPolledJob()
				},
			})
		}
	}
	handler := &workspaceHandler{store: store, csrf: hex.EncodeToString(token), runtime: rt}
	defer handler.Close()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	served := make(chan error, 1)
	defer server.Shutdown(context.Background())
	if native {
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		app, err := desktop.New(desktopWindowOptions(target, filepath.Join(cache, "Storyboard Desk", "gosx-webview")))
		if err != nil {
			server.Close()
			return fmt.Errorf("GoSX native window unavailable: %w; use -browser for browser mode", err)
		}
		if menuErr := applyDesktopMenu(app, target, rt.loggerOrNil()); menuErr != nil && rt.loggerOrNil() != nil {
			rt.Logger.Warn("desktop menu setup failed", "error", menuErr)
		}
		handler.saveFile = app.SaveFileDialog
		go func() { served <- server.Serve(listener) }()
		err = app.Run()
		stop()
		if err != nil {
			server.Shutdown(context.Background())
			return err
		}
	} else {
		go func() { served <- server.Serve(listener) }()
		if open {
			if err := openWorkspaceBrowser(target); err != nil {
				fmt.Fprintln(os.Stderr, "Open the printed loopback address in a browser.")
			}
		}
	}
	select {
	case <-ctx.Done():
		err = server.Shutdown(context.Background())
		serveErr := <-served
		if serveErr != http.ErrServerClosed && err == nil {
			err = serveErr
		}
	case err = <-served:
		stop()
		server.Shutdown(context.Background())
		if err == http.ErrServerClosed {
			err = nil
		}
	}
	return err
}
func openWorkspaceBrowser(target string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	case "darwin":
		command = exec.Command("open", target)
	default:
		if path, err := exec.LookPath("wslview"); err == nil {
			command = exec.Command(path, target)
		} else {
			command = exec.Command("xdg-open", target)
		}
	}
	command.Env = childEnvironment()
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}
func startWorkspace(data string, initialize bool, port int, open, native bool, config AppSettings) error {
	store, err := OpenProjectStore(data, initialize)
	if err != nil {
		return err
	}
	defer store.Close()
	store.settings = &config
	configuredMediaTools = map[string]string{"ffmpeg": config.FFmpeg, "ffprobe": config.FFprobe, "backend": config.MediaBackend, "app_root": config.AppDir}
	return serveWorkspace(store, port, open, native, "GoSX workspace")
}
