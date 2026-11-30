package app

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
	"github.com/GalaxyPay/lute-airgap/signer/internal/platform"
	"github.com/GalaxyPay/lute-airgap/signer/internal/release"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
	"github.com/GalaxyPay/lute-airgap/signer/internal/tui"
)

// An update is one file, as published on the releases page
// (lute-airgap-update-<version>.tar): a tar holding the new system file
// (lute-airgap-update-<version>.efi) and its minisign signature (the same
// name plus .minisig). The file comes from the online computer, so nothing
// about it is trusted until the signature, made with a release key built
// into this version, has been checked against the bytes held in memory.
// Those same bytes are what is written: the file is never read twice.

const (
	updatePrefix = "lute-airgap-update"
	updateSuffix = ".tar"
	// tarSlack is room for the tar's headers and padding and the signature,
	// beyond the system file itself.
	tarSlack = 64 << 10
)

var errNotUpdate = errors.New("it is not a Lute Airgap update file; download it again")

type update struct {
	path          string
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
			// A browser may have added " (1)" to a second download.
			name := strings.ToLower(e.Name())
			if !e.IsDir() && strings.HasPrefix(name, updatePrefix) && strings.HasSuffix(name, updateSuffix) {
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

// unpackUpdate returns the system file and its signature from an update
// tar held in memory. The tar must hold exactly those two files.
func unpackUpdate(data []byte) (image, sig []byte, err error) {
	files := map[string][]byte{}
	r := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, errNotUpdate
		}
		switch h.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
		default:
			return nil, nil, errNotUpdate
		}
		name := path.Base(h.Name)
		if _, dup := files[name]; dup {
			return nil, nil, errNotUpdate
		}
		if files[name], err = io.ReadAll(r); err != nil {
			return nil, nil, errNotUpdate
		}
	}
	if len(files) != 2 {
		return nil, nil, errNotUpdate
	}
	for name, content := range files {
		if strings.HasSuffix(name, ".efi") {
			if sig, ok := files[name+".minisig"]; ok && len(sig) <= 4096 {
				return content, sig, nil
			}
		}
	}
	return nil, nil, errNotUpdate
}

// checkUpdate returns the update at path, or why it cannot be installed.
func (a *app) checkUpdate(path string) (*update, string, bool) {
	name := review.Printable(filepath.Base(path), 70)
	data, err := readCapped(path, platform.MaxSystemBytes+tarSlack)
	if err != nil {
		return nil, fmt.Sprintf("%s: %v.", name, err), false
	}
	image, sig, err := unpackUpdate(data)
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
	return &update{path: path, name: name, version: version, key: key, image: image}, "", false
}

// updateFlow installs a newer version from the transfer stick, then deletes
// the update file from it, as it is of no further use.
// restart is true once it has been installed.
func (a *app) updateFlow() (restart bool, err error) {
	ui := a.ui
	if len(a.releaseKeys) == 0 {
		ui.Message("Updates unavailable", ui.Para(a.trustedKeys(), tui.Yellow), "")
		return false, nil
	}
	var best *update
	var problems []string
	suspicious, installed, leftover := false, false, false
	done, err := a.withTransfer("with the update", func(volume platform.Volume) (bool, error) {
		found := findUpdates(volume)
		if len(found) == 0 {
			ui.Message("No update found", join(
				ui.Para(fmt.Sprintf("There is no update on %s.", volume.Label), nil),
				blank,
				ui.Para(fmt.Sprintf("From the Lute Airgap releases page, download %s-<version>%s and save it, as it is, into the %q folder on the transfer stick.", updatePrefix, updateSuffix, format.TransferDir), nil),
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
		if best == nil {
			return true, nil
		}
		if !ui.Confirm("Install update?", join(
			ui.Para(fmt.Sprintf("Version %s is ready to install. This stick runs %s.", best.version, Version), tui.Bold),
			ui.Para(fmt.Sprintf("Its signature checks out: it was signed with the Lute Airgap release key %s.", best.key.IDString()), tui.Green),
			blank,
			ui.Para("Your accounts and passphrase stay as they are. They are kept on a separate part of this stick, which an update does not touch.", nil),
			blank,
			ui.Para("Do not unplug either stick or switch off the computer until the update says it is done.", tui.Yellow),
		), "Install update", "Cancel") {
			return false, nil
		}
		ui.Busy("Updating", fmt.Sprintf("Installing version %s on this stick. Do not unplug it...", best.version))
		if err := a.platform.InstallSystem(best.image); err != nil {
			ui.Error("Update not installed", err)
			return false, nil
		}
		installed = true
		if err := os.Remove(best.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			leftover = true
		}
		return true, nil
	})
	if err != nil || !done {
		return false, err
	}
	if !installed {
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
	cleanup := ui.Para("The update file has been deleted from the transfer stick.", nil)
	if leftover {
		cleanup = ui.Para("The update file could not be deleted from the transfer stick; the stick may be write-protected. Delete it on the everyday computer.", tui.Yellow)
	}
	ui.Final("Update installed", join(
		ui.Para(fmt.Sprintf("Version %s is installed. Lute Airgap now restarts to start it.", best.version), tui.Green),
		blank,
		ui.Para("Choose this stick from the boot menu again if the computer does not start from it by itself.", nil),
		blank,
		cleanup,
		a.removeNote(),
	), "Restart")
	return true, nil
}
