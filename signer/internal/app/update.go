package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/platform"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
	"github.com/GalaxyPay/lute-airgap/signer/internal/tui"
)

// An update is the new system file, as published on the releases page
// (lute-airgap-update-<version>.efi), and its minisign signature beside it
// (the same name plus .minisig). The file comes from the online computer,
// so nothing about it is trusted until the signature, made with a release
// key built into this version, has been checked against the bytes held in
// memory. Those same bytes are what is written: the file is never read
// twice.

const updateSuffix = ".efi"

type update struct {
	name, version string
	key           release.PublicKey
	image         []byte
}

func findUpdates(volume platform.Volume) []string {
	var found []string
	for _, dir := range []string{filepath.Join(volume.Path, format.TransferDir), volume.Path} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), updateSuffix) {
				found = append(found, filepath.Join(dir, e.Name()))
			}
		}
	}
	return found
}

// readCapped reads a file only if it is no larger than max.
func readCapped(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("it is too large to be a Lute Airgap update")
	}
	return data, nil
}

// checkUpdate returns the update at path, or why it cannot be installed.
func (a *app) checkUpdate(path string) (*update, string, bool) {
	name := review.Printable(filepath.Base(path), 70)
	sig, err := readCapped(path+".minisig", 4096)
	if err != nil {
		return nil, fmt.Sprintf("%s: its signature file, %s.minisig, is missing. Copy both files from the releases page.", name, name), false
	}
	image, err := readCapped(path, platform.MaxSystemBytes)
	if err != nil {
		return nil, fmt.Sprintf("%s: %v.", name, err), false
	}
	version, key, err := release.Check(a.releaseKeys, release.KindUpdate, image, sig)
	if err != nil {
		// A file that fails its signature is the one case that may be an
		// attack rather than a mistake.
		return nil, fmt.Sprintf("%s: %v.", name, err), errors.Is(err, release.ErrBadSignature) || errors.Is(err, release.ErrUnknownKey)
	}
	if !release.Newer(version, Version) {
		return nil, fmt.Sprintf("%s: it is version %s, and this stick already runs %s.", name, version, Version), false
	}
	return &update{name: name, version: version, key: key, image: image}, "", false
}

// updateFlow installs a newer version from the transfer stick. restart is
// true once it has been installed.
func (a *app) updateFlow() (restart bool, err error) {
	ui := a.ui
	if len(a.releaseKeys) == 0 {
		ui.Message("Updates unavailable", ui.Para(a.trustedKeys(), tui.Yellow), "")
		return false, nil
	}
	var best *update
	var problems []string
	suspicious := false
	done, err := a.withTransfer("with the update", func(volume platform.Volume) (bool, error) {
		found := findUpdates(volume)
		if len(found) == 0 {
			ui.Message("No update found", join(
				ui.Para(fmt.Sprintf("There is no update on %s.", volume.Label), nil),
				blank,
				ui.Para(fmt.Sprintf("From the Lute Airgap releases page, download both lute-airgap-update-<version>%s and the file of the same name ending in .minisig, and save them into the %q folder on the transfer stick.", updateSuffix, format.TransferDir), nil),
			), "")
			return false, nil
		}
		ui.Busy("Checking the update", "Checking the signature...")
		for _, path := range found {
			u, problem, bad := a.checkUpdate(path)
			if u == nil {
				problems = append(problems, problem)
				suspicious = suspicious || bad
				continue
			}
			if best == nil || release.Newer(u.version, best.version) {
				best = u
			}
		}
		return true, nil
	})
	if err != nil || !done {
		return false, err
	}
	if best == nil {
		body := []string{}
		for _, p := range problems {
			body = append(body, ui.Para("! "+p, tui.Yellow)...)
		}
		if suspicious {
			body = join(body, blank, ui.Para("A file whose signature does not check out may have been changed on the computer it came from. Do not use it: delete it, and download the update again, ideally on another computer.", tui.Red))
		}
		ui.Message("Nothing installed", join(body, blank, a.removeNote()), "")
		return false, nil
	}

	if !ui.Confirm("Install update?", join(
		ui.Para(fmt.Sprintf("Version %s is ready to install. This stick runs %s.", best.version, Version), tui.Bold),
		ui.Para(fmt.Sprintf("Its signature checks out: it was signed with the Lute Airgap release key %s.", best.key.IDString()), tui.Green),
		blank,
		ui.Para("Your accounts and passphrase stay as they are. They are kept on a separate part of this stick, which an update does not touch.", nil),
		blank,
		ui.Para("Do not unplug this stick or switch off the computer until the update says it is done.", tui.Yellow),
		blank,
		a.removeNote(),
	), "Install update", "Cancel") {
		return false, nil
	}
	ui.Busy("Updating", fmt.Sprintf("Installing version %s on this stick. Do not unplug it...", best.version))
	if err := a.platform.InstallSystem(best.image); err != nil {
		ui.Error("Update not installed", err)
		return false, nil
	}
	ui.Message("Update installed", join(
		ui.Para(fmt.Sprintf("Version %s is installed. Lute Airgap now restarts to start it.", best.version), tui.Green),
		blank,
		ui.Para("Choose this stick from the boot menu again if the computer does not start from it by itself.", nil),
	), "Enter to restart")
	return true, nil
}
