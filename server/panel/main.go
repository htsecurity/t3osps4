// Command ps4-panel is the web control panel of the PS4 home server. It runs unprivileged:
// it reads the state of the machine and leaves one-word requests for a root unit.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 15 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 3 * time.Second
	maxHeaderBytes    = 16 << 10
)

func main() {
	log.SetFlags(0) // the journal already adds the time
	if err := run(); err != nil {
		log.Fatalf("ps4-panel: %v", err)
	}
}

func run() error {
	listen := flag.String("listen", ":80", "address to listen on")
	keyFile := flag.String("key-file", defaultKeyFile(), "file with the access code (default $CREDENTIALS_DIRECTORY/code)")
	temporaryFile := flag.String("temporary-code-file", "/run/ps4-code/code", "where ps4-code leaves the code of a few minutes")
	sessionsFile := flag.String("sessions-file", defaultSessionsFile(), "where the sessions of the house are kept (default $STATE_DIRECTORY/sessions.json; without it, only in memory)")
	requestFile := flag.String("request-file", "/run/ps4-panel/request", "where actions are written for the root unit")
	shareUser := flag.String("share-user", "ps4", "user that opens the shared folder, only to show it")
	root := flag.String("root", "/", "prefix for /proc, /sys, /dev, /run, /var and the measured disk (for tests)")
	flag.Parse()
	if flag.NArg() > 0 {
		return errors.New("unexpected argument: " + flag.Arg(0))
	}

	auth, err := loadAuth(*keyFile, *sessionsFile, time.Now)
	if err != nil {
		return err
	}
	auth.temporary = temporaryCode{*temporaryFile, func() *int64 { return readUptime(filepath.Join(*root, "/proc/uptime")) }}
	system := System{
		thermometer: &thermometer{},
		fan:         &fanReader{},
		root:        *root,
		instance:    rand.Text(),
		probe:       probeLocal,
	}
	app := &Server{
		auth:        auth,
		system:      system,
		stats:       newMonitor(system),
		requestFile: *requestFile,
		shareUser:   *shareUser,
		hostname:    os.Hostname,
	}
	go app.stats.run()
	return serve(*listen, app.handler())
}

func defaultKeyFile() string {
	if dir := os.Getenv("CREDENTIALS_DIRECTORY"); dir != "" {
		return filepath.Join(dir, "code")
	}
	return ""
}

func defaultSessionsFile() string {
	if dir := os.Getenv("STATE_DIRECTORY"); dir != "" {
		return filepath.Join(dir, "sessions.json")
	}
	return ""
}

// networkOf takes "0.0.0.0" at its word. For Go it also means every IPv6 address, and those of a
// home are often reachable from the whole internet, because no router hides them.
func networkOf(listen string) string {
	if address, err := netip.ParseAddrPort(listen); err == nil && address.Addr().Is4() {
		return "tcp4"
	}
	return "tcp"
}

func serve(listen string, handler http.Handler) error {
	server := &http.Server{
		Addr:              listen,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listener, err := net.Listen(networkOf(listen), listen)
	if err != nil {
		return err
	}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	log.Printf("ps4-panel: starting on %s", listen)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	closing, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return server.Shutdown(closing)
}
