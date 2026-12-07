// The Lute Airgap signer. On the stick, init starts it on the first console
// with LUTE_AIRGAP_APPLIANCE=1 and restarts it if it ever exits.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/GalaxyPay/lute-airgap/signer/internal/app"
	"github.com/GalaxyPay/lute-airgap/signer/internal/platform"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/tui"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(app.Version)
		return
	}
	// The image build checks which keys a signer trusts, so that a test key
	// never reaches a release image. Each is printed whole, as in a .pub
	// file's second line: an id alone could be the same for another key.
	if len(os.Args) > 1 && os.Args[1] == "--release-keys" {
		for _, k := range release.Keys() {
			fmt.Println(k.String())
		}
		return
	}

	// Keep secrets out of anything that outlives the process: no core dump,
	// no ptrace by another process, no page ever swapped. The appliance has
	// neither swap nor core dumps to begin with; this covers development
	// machines and is harmless where it fails.
	_ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
	_ = unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{})
	_ = unix.Mlockall(unix.MCL_CURRENT | unix.MCL_FUTURE)

	var p platform.Platform
	if os.Getenv("LUTE_AIRGAP_APPLIANCE") == "1" {
		p = &platform.Appliance{}
	} else {
		p = platform.NewDev()
	}

	// The platform looks at the attached keyboards each time keys arrive.
	term, err := tui.OpenConsole(p.NoticeKeys)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	// In raw mode Ctrl-C arrives as a key, which the screens ignore. These
	// cover signals sent from elsewhere: restore the terminal, do not leave
	// it raw.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sig
		term.Close()
		os.Exit(130)
	}()

	exit, err := app.Run(term, p, app.Options{})
	term.Close()
	if err != nil {
		// No secret reaches this message: errors never carry key material.
		fmt.Fprintln(os.Stderr, "Lute Airgap stopped unexpectedly:", err)
		os.Exit(1)
	}
	switch exit {
	case app.Poweroff:
		fmt.Println("Powering off...")
		p.Poweroff()
	case app.Restart:
		fmt.Println("Restarting...")
		p.Restart()
	}
}
