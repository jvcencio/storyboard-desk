package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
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

func serveWorkspace(store *ProjectStore, port int, open, native, planning bool, label string) error {
	if _, err := editorManifest(); err != nil {
		return err
	}
	// Each page validates its active project. One unreadable sibling must
	// not prevent the workspace from starting.
	store.mu.Lock()
	storeErr := store.checkReader()
	store.mu.Unlock()
	if storeErr != nil {
		return storeErr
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
	if planning {
		target += "?view=planning"
	}
	fmt.Printf("%s: %s\n", label, target)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	handler := &workspaceHandler{store: store, csrf: hex.EncodeToString(token)}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	served := make(chan error, 1)
	defer server.Shutdown(context.Background())
	if native {
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		app, err := desktop.New(desktop.Options{Title: "Storyboard Desk · GoSX", AppID: "com.gosx.storyboarddesk", Version: "0.12.0", Width: 1440, Height: 960, URL: target, UserDataDir: filepath.Join(cache, "Storyboard Desk", "gosx-webview"), BackgroundColor: "#f4f3ed", NativeBridge: false})
		if err != nil {
			server.Close()
			return fmt.Errorf("GoSX native window unavailable: %w; use -browser for browser mode", err)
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
func startWorkspace(data string, initialize bool, port int, open, native, planning bool, config AppSettings) error {
	store, err := OpenProjectStore(data, initialize)
	if err != nil {
		if planning && !native && port > 0 && errors.Is(err, errProjectStoreOwned) {
			path, pathErr := filepath.EvalSymlinks(data)
			if pathErr != nil {
				return err
			}
			path, pathErr = filepath.Abs(path)
			if pathErr != nil {
				return err
			}
			target := fmt.Sprintf("http://127.0.0.1:%d/", port)
			ready, checkErr := backgroundReady(target, storageIdentity(path))
			if checkErr != nil {
				return checkErr
			}
			if ready {
				target += "?view=planning"
				fmt.Println("Song planning is already open at", target)
				if open {
					return openWorkspaceBrowser(target)
				}
				return nil
			}
		}
		return err
	}
	defer store.Close()
	store.settings = &config
	configuredMediaTools = map[string]string{"ffmpeg": config.FFmpeg, "ffprobe": config.FFprobe, "backend": config.MediaBackend, "app_root": config.AppDir}
	return serveWorkspace(store, port, open, native, planning, "GoSX workspace")
}
