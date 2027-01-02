// Command loft-ndms is the Entware client for KeeneticOS.
//
// With no -session it serves the LAN page and starts one child per enabled
// connection. A child is this binary again: loft-ndms -session <id>.
// The child asks ndmc for OpkgTunN, then opens opkgtunN. No default route.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/a3app/loft/clients/NDMS"
	"github.com/a3app/loft/internal/protect"
	"github.com/a3app/loft/internal/version"
)

// main is the parent, or one child when -session is set.
// A child returns without Fatal when the context was cancelled, so
// SIGTERM is a clean ndmc down rather than a logged failure.
// The parent creates the sample YAML only when the file is missing,
// mode 0600, then runs the supervisor beside the LAN page. Serve blocks
// until the signal; StopAll then asks every child to bring its OpkgTun down.
func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("loft: ")
	version.ExitIfAsked("loft-ndms", os.Args[1:])
	fs := flag.NewFlagSet("loft-ndms", flag.ExitOnError)
	cfgPath := fs.String("c", "/opt/etc/loft/client.yaml", "config file")
	session := fs.String("session", "", "run one connection and exit with it")
	state := fs.String("state", "", "directory for per-connection status JSON")
	showVer := fs.Bool("version", false, "print program and protocol versions")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if *showVer {
		version.Print("loft-ndms")
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *session != "" {
		err := ndms.RunSession(ctx, *cfgPath, *session, *state)
		if err != nil && ctx.Err() == nil {
			log.Fatalf("session: %s", protect.Result(err))
		}
		return
	}
	if err := ensureConfig(*cfgPath); err != nil {
		log.Fatal(err)
	}
	st := ndms.OpenStore(*cfgPath)
	sup := &ndms.Sup{Store: st, State: *state, Ring: ndms.NewRing(80)}
	panel := &ndms.Panel{Store: st, Sup: sup}
	go sup.Loop(ctx)
	if err := panel.Serve(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
	sup.StopAll()
}

// sampleYAML is also pack/client.yaml.sample. check_updates is explicit:
// a missing bool would stay false. When it is true, a newer package from
// the channel baked at build time is installed.
const sampleYAML = `listen:
  http: ":8090"
keenetic:
  # Host stays loopback. KeeneticOS 5 checks /auth on the private interface.
  auth: http://127.0.0.1/auth
  rci: http://127.0.0.1:79/rci/show/ip/route
  check_updates: true
connections: []
`

// ensureConfig creates path, mode 0600, when it does not exist.
// An existing file is left as the operator wrote it.
func ensureConfig(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sampleYAML), 0o600)
}
