# Security policy

## Reporting a vulnerability

Please report security problems privately, following
[Lute's security policy](https://github.com/GalaxyPay/lute/blob/main/SECURITY.md),
rather than in a public issue or pull request. Say that the report is about
Lute Airgap, and include the version (on the stick: Device > About this
device; on the phone: the Device tab) and whether it is the stick, the
phone app or the npm package.

Useful in a report:

- what an attacker needs: the request file, a USB device, physical access,
  a modified wallet, and so on;
- what they gain: a signature the user did not see, a key or recovery
  phrase, a way past an airgap check, a different update installed;
- steps or a file that shows it.

## Supported versions

Only the latest release is supported. Fixes ship as a new release, which a
stick or phone already set up installs from an update file; there are no
patches to older versions.

## What is in scope

The security model, its defenses and its known limits are described in
[technical/security-model.md](technical/security-model.md). Something it
lists under "Limits" is known, but a way to make one of those limits worse
than described is still worth reporting.
