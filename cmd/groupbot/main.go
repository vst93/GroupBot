package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	piextension "groupbot/extensions/pi"
	"groupbot/internal/api"
	"groupbot/internal/backup"
	"groupbot/internal/config"
	"groupbot/internal/execution/acp"
	native "groupbot/internal/execution/pi"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("groupbot stopped", "error", err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		args = []string{"desktop"}
	}
	root, err := config.DefaultDir()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.StringVar(&root, "data-dir", root, "private configuration and data directory")
	var input, output, remote string
	var legacy bool
	if args[0] == "init" {
		flags.BoolVar(&legacy, "legacy", false, "initialize a legacy workspace for compatibility testing")
	}
	if args[0] == "desktop" {
		flags.StringVar(&remote, "remote", "", "open a remote GroupBot HTTPS origin")
	}
	if args[0] == "backup" {
		flags.StringVar(&output, "output", "", "new backup archive path")
	}
	if args[0] == "restore" {
		flags.StringVar(&input, "input", "", "backup archive path")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	switch args[0] {
	case "init":
		initialize := config.InitDesktop
		if legacy {
			initialize = config.Init
		}
		if err := initialize(root); err != nil {
			return err
		}
		if _, err := config.Load(root); err != nil {
			return err
		}
		fmt.Printf("Initialized GroupBot in %s\nOwner token is stored in owner.token; it is not printed.\n", root)
		return nil
	case "desktop":
		return desktop(root, remote, openBrowser)
	case "serve":
		return serve(root, nil)
	case "backup":
		if output == "" {
			return errors.New("backup requires --output")
		}
		report, err := backup.Create(context.Background(), root, output)
		if err != nil {
			return err
		}
		fmt.Printf("Backup created at %s (%d files); %d external workspaces excluded.\n", report.Path, report.FileCount, report.ExternalWorkspaceCount)
		return nil
	case "restore":
		if input == "" {
			return errors.New("restore requires --input")
		}
		report, err := backup.Restore(context.Background(), input, root)
		if err != nil {
			return err
		}
		fmt.Printf("Backup restored to %s (%d files); %d external workspaces remain external and were not restored.\n", report.Path, report.FileCount, report.ExternalWorkspaceCount)
		return nil
	default:
		return errors.New("unknown command; use desktop, init, serve, backup, or restore")
	}
}
func serve(root string, onReady func(*net.TCPAddr)) error {
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	openStore := storage.Open
	if cfg.NativeDevelopment {
		openStore = storage.OpenNativeDevelopment
	}
	store, err := openStore(filepath.Join(root, "data", "groupbot.db"))
	if err != nil {
		return err
	}
	defer store.Close()
	router := &runtime.Router{Models: cfg.Models, Mock: runtime.Mock{ChunkDelay: 10 * time.Millisecond}}
	if cfg.PiWorker != "" {
		node, err := exec.LookPath("node")
		if err != nil {
			return errors.New("Pi worker requires Node.js on PATH")
		}
		router.Pi = &runtime.Pi{NodePath: node, WorkerPath: cfg.PiWorker, DataDir: filepath.Join(root, "runtimes", "pi")}
	}
	if cfg.CodexPath != "" {
		router.Codex = &runtime.Codex{BinaryPath: cfg.CodexPath, DataDir: filepath.Join(root, "runtimes", "codex")}
	}
	if cfg.ACPPath != "" {
		router.ACP = &runtime.ACP{Client: &acp.Client{Command: cfg.ACPPath, SessionRefsPath: filepath.Join(root, "runtimes", "acp", "sessions.json")}, CWD: root}
	}
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	var worker *service.Service
	limits := service.Limits{PerAgent: cfg.MaxAgentRuns, PerGroup: cfg.MaxGroupRuns}
	if cfg.BuiltinNativeExtension && native.PlatformSupported {
		var cleanup func()
		cfg.NativeExtension, cleanup, err = piextension.Materialize()
		if err != nil {
			return err
		}
		defer cleanup()
	}
	if cfg.NativeDevelopment && cfg.NativeExtension != "" && native.PlatformSupported {
		_, port, splitErr := net.SplitHostPort(listener.Addr().String())
		if splitErr != nil {
			return splitErr
		}
		worker, err = service.StartNative(store, router, cfg.MaxConcurrentRuns, cfg.ContextMaxBytes, &native.ChatPort{Extension: cfg.NativeExtension, APIURL: "http://127.0.0.1:" + port}, filepath.Join(root, "runtimes", "pi-native"), limits)
	} else {
		worker, err = service.Start(store, router, cfg.MaxConcurrentRuns, cfg.ContextMaxBytes, limits)
	}
	if err != nil {
		return err
	}
	defer worker.Close()
	models := runtime.ModelViews(cfg.Models)
	for i := range models {
		if models[i].Runtime == "codex" {
			// Configured means the CLI path is set; it does not imply valid login or connectivity.
			models[i].Configured = router.Codex != nil
		}
		if models[i].Runtime == "acp" {
			// Configured means an ACP bridge path is set; handshake and model access remain runtime facts.
			models[i].Configured = router.ACP != nil
		}
	}
	server := &http.Server{Handler: api.New(worker, cfg.Token, api.Options{TestReceiptPublicKey: cfg.TestReceiptPublicKey, Models: models, PiEnabled: router.Pi != nil, CodexEnabled: router.Codex != nil, ACPEnabled: router.ACP != nil, NativeDevelopment: cfg.NativeDevelopment, FeishuVerificationToken: cfg.FeishuVerificationToken}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	slog.Info("groupbot listening", "address", listener.Addr().String(), "pi_enabled", router.Pi != nil)
	if onReady != nil {
		onReady(listener.Addr().(*net.TCPAddr))
	}
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	worker.Close() // Stop scheduling and let authenticated event streams close before HTTP shutdown.
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		_ = server.Close()
		return err
	}
	if err := <-result; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
