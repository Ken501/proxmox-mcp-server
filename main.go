// Command proxmox-mcp-server lets AI assistants work with a Proxmox VE cluster through
// the Model Context Protocol.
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
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ken501/proxmox-mcp-server/internal/api"
	"github.com/Ken501/proxmox-mcp-server/internal/proxmox"
	"github.com/Ken501/proxmox-mcp-server/internal/server"
)

// version is set at build time.
var version = ""

// minToken is the shortest access token the HTTP server accepts.
const minToken = 32

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "proxmox-mcp-server:", err)
			os.Exit(1)
		}
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) error {
	env := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	fs := flag.NewFlagSet("proxmox-mcp-server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	modeName := fs.String("mode", env("PROXMOX_MCP_MODE", "read-only"), "what the server may do: read-only, operate, manage or admin (PROXMOX_MCP_MODE)")
	transport := fs.String("transport", env("PROXMOX_MCP_TRANSPORT", "stdio"), "stdio or http (PROXMOX_MCP_TRANSPORT)")
	listen := fs.String("listen", env("PROXMOX_MCP_LISTEN", "127.0.0.1:8000"), "address of the HTTP server (PROXMOX_MCP_LISTEN)")
	tlsCert := fs.String("tls-cert", env("PROXMOX_MCP_TLS_CERT", ""), "certificate file, to serve HTTPS (PROXMOX_MCP_TLS_CERT)")
	tlsKey := fs.String("tls-key", env("PROXMOX_MCP_TLS_KEY", ""), "private key file, to serve HTTPS (PROXMOX_MCP_TLS_KEY)")
	apiTools := fs.String("api-tools", env("PROXMOX_MCP_API_TOOLS", ""), "also add one tool per API call for these comma-separated groups, or all (PROXMOX_MCP_API_TOOLS)")
	uploadDir := fs.String("upload-dir", env("PROXMOX_MCP_UPLOAD_DIR", ""), "directory upload_file may read; unset turns the tool off (PROXMOX_MCP_UPLOAD_DIR)")
	logLevel := fs.String("log-level", env("PROXMOX_MCP_LOG_LEVEL", "info"), "debug, info, warn or error (PROXMOX_MCP_LOG_LEVEL)")
	showVersion := fs.Bool("version", false, "print the version and exit")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, "Usage: proxmox-mcp-server [flags]\n\n"+
			"Connection to Proxmox VE, from the environment:\n"+
			"  PROXMOX_URL                   for example https://pve.example.com:8006\n"+
			"  PROXMOX_TOKEN_ID              user@realm!token\n"+
			"  PROXMOX_TOKEN_SECRET          the token's secret, or\n"+
			"  PROXMOX_TOKEN_SECRET_FILE     a file that holds it\n"+
			"  PROXMOX_CA_FILE               CA that signed the API's certificate\n"+
			"  PROXMOX_INSECURE_SKIP_VERIFY  true turns off certificate checks\n\n"+
			"Access to the HTTP server, from the environment:\n"+
			"  PROXMOX_MCP_TOKEN             access token clients must send, or\n"+
			"  PROXMOX_MCP_TOKEN_FILE        a file that holds it\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *showVersion {
		_, _ = fmt.Fprintln(os.Stdout, buildVersion())
		return nil
	}

	mode, err := api.ParseMode(*modeName)
	if err != nil {
		return err
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(*logLevel)); err != nil {
		return fmt.Errorf("unknown log level %q", *logLevel)
	}
	// Standard output belongs to the stdio transport, so logs go to standard error.
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))

	secret, err := secretFrom(getenv, "PROXMOX_TOKEN_SECRET")
	if err != nil {
		return err
	}
	insecure := false
	if v := getenv("PROXMOX_INSECURE_SKIP_VERIFY"); v != "" {
		if insecure, err = strconv.ParseBool(v); err != nil {
			return errors.New("PROXMOX_INSECURE_SKIP_VERIFY must be true or false")
		}
	}
	if insecure {
		log.Warn("not checking Proxmox's certificate: anyone on the network path can read the API token; set PROXMOX_CA_FILE instead")
	}
	client, err := proxmox.NewClient(proxmox.Config{
		URL: getenv("PROXMOX_URL"), TokenID: getenv("PROXMOX_TOKEN_ID"), TokenSecret: secret,
		CAFile: getenv("PROXMOX_CA_FILE"), InsecureSkipVerify: insecure, ReadOnly: mode == api.ReadOnly,
	})
	if err != nil {
		return err
	}
	catalog, err := api.Load()
	if err != nil {
		return err
	}
	var groups []string
	for _, g := range strings.Split(*apiTools, ",") {
		if g = strings.TrimSpace(g); g != "" {
			groups = append(groups, g)
		}
	}
	s, err := server.New(server.Options{
		Client: client, Catalog: catalog, Mode: mode, APITools: groups, UploadDir: *uploadDir, Version: buildVersion(), Log: log,
	})
	if err != nil {
		return err
	}

	log.Info("starting", "version", buildVersion(), "mode", mode.String(), "transport", *transport)
	switch *transport {
	case "stdio":
		if err := s.Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
			return err
		}
		return nil
	case "http":
		token, err := secretFrom(getenv, "PROXMOX_MCP_TOKEN")
		if err != nil {
			return err
		}
		if err := checkAccess(*listen, token); err != nil {
			return err
		}
		if (*tlsCert == "") != (*tlsKey == "") {
			return errors.New("--tls-cert and --tls-key go together")
		}
		if token == "" {
			log.Warn("no access token set: every program on this computer can use the server")
		}
		return serve(ctx, server.Handler(s, token, log), *listen, *tlsCert, *tlsKey, log)
	}
	return fmt.Errorf("unknown transport %q: use stdio or http", *transport)
}

// checkAccess refuses to open the server to a network without an access token.
func checkAccess(listen, token string) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("listen address %q must look like 127.0.0.1:8000", listen)
	}
	if token != "" {
		if len(token) < minToken {
			return fmt.Errorf("PROXMOX_MCP_TOKEN must have at least %d characters; create one with: openssl rand -hex 32", minToken)
		}
		return nil
	}
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("listening on %s opens the server to the network, so it needs an access token: set PROXMOX_MCP_TOKEN or PROXMOX_MCP_TOKEN_FILE", listen)
}

func serve(ctx context.Context, h http.Handler, listen, cert, key string, log *slog.Logger) error {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("listening", "address", l.Addr().String(), "path", "/mcp", "tls", cert != "")
	if cert != "" {
		err = srv.ServeTLS(l, cert, key)
	} else {
		err = srv.Serve(l)
	}
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

// secretFrom reads a secret from the variable name, or from the file name_FILE points to.
func secretFrom(getenv func(string) string, name string) (string, error) {
	value, file := getenv(name), getenv(name+"_FILE")
	if file == "" {
		return strings.TrimSpace(value), nil
	}
	if value != "" {
		return "", fmt.Errorf("set %s or %s_FILE, not both", name, name)
	}
	raw, err := os.ReadFile(file) //nolint:gosec // the operator chooses the file
	if err != nil {
		return "", fmt.Errorf("read %s_FILE: %w", name, err)
	}
	return strings.TrimSpace(string(raw)), nil
}

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
