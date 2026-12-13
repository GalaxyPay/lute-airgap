# Set up a phone

This page takes you from a spare Android phone to the Lute Airgap welcome
screen. Allow about half an hour.

## What the phone can and cannot promise

The [stick](make-the-stick.md) cannot go online: the system on it has no
networking code at all. A phone is different. It has Wi-Fi, mobile data
and Bluetooth, and Android will use them if they are turned on.

Lute Airgap does what an app can:

- It has no permission to use a network, so Android refuses it any
  connection.
- It keeps your keys locked unless airplane mode is on and the phone is
  connected to no network at all. If either changes while the keys are
  open, it locks them at once.
- It keeps your keys locked while an accessibility service that you
  installed (an app that can read the screen and tap for you) is turned
  on, and warns you about one that came with the phone.

What it cannot do is stop the phone itself from going online. **The phone
stays offline because you set it up as this page describes and keep it
that way:** no SIM card, airplane mode on, Wi-Fi and Bluetooth off, and
nothing else installed. The locked-down setup below makes that much
easier to keep.

## What you need

- **An Android phone, used for nothing else.** Android 8 or later. The
  best choice is a **recent Google Pixel**, ideally running
  [GrapheneOS](https://grapheneos.org/), a hardened version of Android
  whose installer starts the phone afresh. A Pixel with Google's own
  Android, fully updated, is a good choice too. Most other phones work:
  a recent one that has had its latest updates is better than an old one.
  A phone that cannot keep keys in secure hardware is refused when you
  choose your passphrase.
- **No SIM card.** Take it out and keep it out. If the phone has an eSIM,
  delete it.
- **Your everyday computer**, with [Lute](https://lute.app) and a
  **webcam**: Lute reads the phone's signatures with it.
- **A USB cable** between the phone and the computer, for the locked-down
  setup.
- **A USB stick** that fits the phone (USB-C, or with an adapter), for
  updates later.
- **Pen and paper.**

## Locked down, or a plain install?

There are two ways to set the phone up. Choose before you start: changing
your mind later means resetting the phone, which erases the keys on it
(you then restore them from their recovery phrases).

- **Locked down (recommended).** The phone is reset, and Lute Airgap
  becomes its owner. The phone then runs Lute Airgap only. Wi-Fi,
  Bluetooth and mobile networks cannot be set up, no other app can be
  installed, and USB debugging is off. It takes a reset and two commands
  on your computer.
- **A plain install.** Lute Airgap is installed like any other app, and
  the rest of the phone is left as it is. Everything else on it is up to
  you. The **Device** page says **Not locked down**.

## 1. Download the app

On your everyday computer:

1. Download `lute-airgap-android-<version>.apk` from the
   [releases page](https://github.com/GalaxyPay/lute-airgap/releases).

Lute Airgap is not in Google Play or any other app store, and never will
be. An app of that name in a store did not come from this project.

<details>
<summary>Checking the download (recommended)</summary>

Every release is signed with the Lute Airgap release key. Checking the
signature proves the app is the one the project published, not one
changed on the way or on your computer.

1. Install [minisign](https://jedisct1.github.io/minisign/).
2. Download `lute-airgap-android-<version>.apk.minisig` next to the app.
3. Run this, with the release key written out in full:

   ```sh
   minisign -Vm lute-airgap-android-<version>.apk -P RWSC09uePcj7QBO+BD0Lt23SDD6lDq2/jtSGX0y9M97i26YvKYzTzjjN
   ```

It must say **Signature and comment signature verified**, followed by
`lute-airgap-android` and the version you meant to download. Anything
else: do not use the file.

Your everyday computer could in principle lie about the result. If you
can, check the signature on a second computer that you trust, too.

</details>

## 2a. Locked down

**Start with an up-to-date phone that has been reset.** Either:

- **Install GrapheneOS** on a Pixel with its
  [web installer](https://grapheneos.org/install/web), which erases the
  phone; or
- **Update, then reset.** Connect the phone to Wi-Fi and install every
  system update until it says it is up to date (on many phones,
  **Settings** > **System** > **Software updates**). Then reset it to
  factory settings (usually **Settings** > **System** > **Reset
  options** > **Erase all data**). The reset keeps the updates and
  forgets the Wi-Fi network along with everything else.

Then, on the phone:

1. Go through Android's setup, and **skip everything** you can: no Wi-Fi,
   no Google account, no other account, no backup, and no screen lock
   (PIN, pattern or password). Android does not allow an app to own the
   phone once any account has been added to it. Lute Airgap's own Unlock
   screen takes the place of the screen lock.
2. Turn on **airplane mode**, and check that Wi-Fi and Bluetooth are off.
3. Turn on USB debugging: open **Settings** > **About phone** and tap
   **Build number** seven times. Then open **Settings** > **System** >
   **Developer options** and turn on **USB debugging**.

On your computer:

1. Install Android's
   [platform tools](https://developer.android.com/tools/releases/platform-tools),
   which provide the `adb` command.
2. Connect the phone with the USB cable. On the phone, allow USB debugging
   from this computer when it asks.
3. In a terminal, in the folder you downloaded the app to, run:

   ```sh
   adb install lute-airgap-android-<version>.apk
   adb shell dpm set-device-owner app.lute.airgap/.AdminReceiver
   ```

   The second command must say **Success: Device owner set**. If it says
   there are already accounts on the device, see
   [If something goes wrong](troubleshooting.md#setting-up-a-phone).

4. Unplug the cable.

Open **Lute Airgap** on the phone. It locks the phone down straight away:

- Only Lute Airgap runs. It becomes the phone's home screen, so the phone
  opens into it, also after a restart, and other apps cannot be opened.
  Android's own network settings and file picker still open from inside
  it, where a step needs them.
- Wi-Fi, Bluetooth and mobile networks cannot be set up, and Bluetooth is
  kept off.
- No other app can be installed, and no second user added.
- USB sticks are not read and the phone does not share its files over
  USB, except for the moment an update is read.
- USB debugging is off, so `adb` no longer reaches the phone.
- Screenshots and screen recording are blocked, and only Android's own
  keyboard and accessibility services can run.
- Android's lock screen, with its notifications, is gone: the phone wakes
  straight into Lute Airgap's Unlock screen, and the keys need your device
  passphrase. If the phone has a screen lock after all, Android keeps it,
  and you unlock twice.

Two things stay as they were, on purpose. **Airplane mode** is left to
you, because Android cannot hold it on, only forbid it: the app checks
it every time instead, and its Unlock screen offers **Turn on airplane
mode** when it is off. And a **factory reset** always works, so the phone
can never be locked away from you.

## 2b. A plain install

1. Take out the SIM card, turn on **airplane mode**, and check that Wi-Fi,
   Bluetooth and NFC are off.
2. Copy `lute-airgap-android-<version>.apk` to the phone, with the USB
   cable or on a USB stick.
3. Open it in the phone's **Files** app. Android asks whether to allow
   installing apps from that source: allow it, install, then turn that
   permission off again.
4. Uninstall or disable every app you can do without, and install nothing
   else. Turn off any accessibility service: Lute Airgap keeps your keys
   locked while one you installed is on, and warns about one that came
   with the phone.
5. If you turned on **Developer options** (for USB debugging, say), turn
   USB debugging and wireless debugging off, then Developer options
   itself, in **Settings** > **System** > **Developer options**. A
   computer allowed to debug the phone can read its screen and tap for
   you, so Lute Airgap keeps your keys locked while either is on.

## 3. Check that the app is genuine

On the phone, open Lute Airgap. If it shows the welcome screen, you can do
this check later, from the **Device** tab once you have chosen a
passphrase.

The **Device** page shows the app's signing certificate. It must be
exactly:

```text
0B:4B:64:4F:1B:80:9F:21:BB:21:23:8E:E4:2D:3A:AE:35:E1:E0:75:E3:16:44:DC:DD:12:44:06:E8:10:F7:4F
```

and the release keys must be `40FBC83D9EDBD382`.

If either is different, this is not the official app. Do not use it:
reset the phone and start again from a download you have checked.

This page is the app's own word about itself: an app that was tampered
with could show the right values anyway. It catches a mistake, such as
the wrong file, but the signature check in step 1, on a computer you
trust, is what proves the app is genuine.

The same page shows the airgap check. A locked-down phone shows **Locked
down**; a plain install shows **Not locked down**. Anything in red keeps
your keys locked until you fix it.

## 4. Find your way around

- **Accounts**, at the bottom left, lists your accounts.
- **Sign**, in the middle, opens the camera to read a request from Lute.
- **Device**, at the bottom right, shows the airgap check, the version,
  updates and, from the cog at the top right, the settings.
- **Back**, where a page has one, is at the bottom, next to the page's
  main button.

Next: [create your first account](use-the-phone.md).
