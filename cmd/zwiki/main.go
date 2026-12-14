// Command zwiki serves a folder of markdown notes as a wiki.
//
//	zwiki [flags] [folder]          browse and edit the folder (default: current folder)
//	zwiki export [flags] [folder]   write the wiki as a static HTML site
//	zwiki version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/emmanuelay/zwiki/internal/config"
	"github.com/emmanuelay/zwiki/internal/export"
	"github.com/emmanuelay/zwiki/internal/server"
	"github.com/emmanuelay/zwiki/internal/watch"
	"github.com/emmanuelay/zwiki/internal/wiki"
	"github.com/emmanuelay/zwiki/web"
)

// Set by goreleaser.
var (
	version = "dev"
	commit  = ""
	date    = ""
)

const defaultPort = 1337

func main() {
	log.SetFlags(log.Ltime)
	args := os.Args[1:]
	var err error
	switch {
	case len(args) > 0 && args[0] == "export":
		err = runExport(args[1:])
	case len(args) > 0 && (args[0] == "version" || args[0] == "-version" || args[0] == "--version"):
		fmt.Println(versionString())
	default:
		err = runServe(args)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "zwiki:", err)
		os.Exit(1)
	}
}

func versionString() string {
	s := "zwiki " + version
	if commit != "" {
		s += " (" + commit + ", " + date + ")"
	}
	return s
}

func usage(fs *flag.FlagSet, synopsis string) func() {
	return func() {
		fmt.Fprintf(fs.Output(), "Usage: %s\n\nFlags:\n", synopsis)
		fs.PrintDefaults()
	}
}

// folderArg picks the wiki folder: the positional argument, else -path,
// else the current folder.
func folderArg(fs *flag.FlagSet, pathFlag string) (string, error) {
	dir := pathFlag
	switch fs.NArg() {
	case 0:
	case 1:
		dir = fs.Arg(0)
	default:
		return "", fmt.Errorf("expected one folder, got %d arguments", fs.NArg())
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", dir)
	}
	return abs, nil
}

func loadWiki(dir string, readOnly bool) (*wiki.Wiki, error) {
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	if readOnly {
		cfg.ReadOnly = true
	}
	return wiki.Open(dir, cfg)
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("zwiki", flag.ExitOnError)
	fs.Usage = usage(fs, "zwiki [flags] [folder]")
	pathFlag := fs.String("path", ".", "wiki folder (same as the folder argument)")
	host := fs.String("host", "127.0.0.1", "address to listen on; use 0.0.0.0 to share on your network")
	port := fs.Int("port", defaultPort, "port; if the default is taken, the next free one is used")
	open := fs.Bool("open", false, "open the wiki in your browser")
	readOnly := fs.Bool("read-only", false, "don't allow editing, creating, moving or deleting")
	verbose := fs.Bool("verbose", false, "log every API request")
	fs.Parse(args)

	dir, err := folderArg(fs, *pathFlag)
	if err != nil {
		return err
	}
	portSet := false
	fs.Visit(func(f *flag.Flag) { portSet = portSet || f.Name == "port" })

	w, err := loadWiki(dir, *readOnly)
	if err != nil {
		return err
	}
	defer w.Close()

	watcher, err := watch.Start(dir, w, 300*time.Millisecond)
	if err != nil {
		return err
	}
	defer watcher.Close()

	ln, err := listen(*host, *port, !portSet)
	if err != nil {
		return err
	}
	local := isLoopback(*host)
	srv := &http.Server{
		Handler: server.New(w, web.Files, server.Options{
			LocalOnly: local,
			Verbose:   *verbose,
			Version:   version,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	url := "http://localhost:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	if !local {
		url = "http://" + ln.Addr().String()
	}
	mode := ""
	if w.Config.ReadOnly {
		mode = " (read-only)"
	}
	fmt.Printf("zwiki %s: %s%s\n  serving %s\n", version, url, mode, dir)
	if !local {
		fmt.Println("  warning: listening on the network; anyone who can reach this address can read and edit the wiki")
	}
	if *open {
		openBrowser(url)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		fmt.Println("\nshutting down")
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		// Open event streams never finish by themselves; don't wait on them long
		if err := srv.Shutdown(shutdown); err != nil {
			srv.Close()
		}
	}
	return nil
}

// listen binds host:port. With tryNext, a busy port moves on to the next
// one (up to 20 tries), so a second wiki can run next to the first.
func listen(host string, port int, tryNext bool) (net.Listener, error) {
	tries := 1
	if tryNext {
		tries = 20
	}
	var lastErr error
	for i := range tries {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port+i)))
		if err == nil {
			return ln, nil
		}
		lastErr = err
		if !errors.Is(err, syscall.EADDRINUSE) {
			break
		}
	}
	return nil, lastErr
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("could not open the browser: %v", err)
	}
}

func runExport(args []string) error {
	fs := flag.NewFlagSet("zwiki export", flag.ExitOnError)
	fs.Usage = usage(fs, "zwiki export [flags] [folder]")
	pathFlag := fs.String("path", ".", "wiki folder (same as the folder argument)")
	out := fs.String("out", "zwiki-site", "folder to write the site to; it must be empty or not exist")
	fs.Parse(args)

	dir, err := folderArg(fs, *pathFlag)
	if err != nil {
		return err
	}
	w, err := loadWiki(dir, true)
	if err != nil {
		return err
	}
	defer w.Close()

	n, err := export.Site(w, web.Files, *out)
	if err != nil {
		return err
	}
	fmt.Printf("exported %d notes to %s\n", n, *out)
	return nil
}
