# If something goes wrong

## Starting the stick

**The computer starts normally instead of from the stick.**
Switch it off fully, plug in the key stick, and press the boot menu key
repeatedly from the moment you switch on. The key is listed in
[Make the stick](make-the-stick.md#_2-start-the-offline-computer-from-the-key-stick).
If the stick is not in the list, try another USB port, or make the stick
again.

**It shows a "security violation", or the stick is refused.**
The computer has _Secure Boot_ turned on. Open its firmware settings
(usually F2 or Del at power-on), find **Secure Boot**, turn it off, save and
try again. This does not harm the computer's normal system. Windows with
BitLocker may ask for its recovery key afterwards; have it at hand, or turn
Secure Boot back on when you are done.

**The screen stays black, or the keyboard does nothing.**
Try a plain USB keyboard and a different USB port. Very new laptops, and
Apple computers from 2016 on with built-in keyboards, may not be supported
yet. Very old PCs (before about 2012) cannot start the stick.

**It says "This computer is not airgapped" and will not continue.**
Lute Airgap found a way onto a network, which should be impossible. The
stick may have been changed. Do not use it. Make a new one from the
official image on a computer you trust.

**It says the key storage is unavailable.**
The stick was not written completely, or is damaged. Make it again. If it
held accounts, restore them from their recovery phrases.

**It says more than one stick with a Lute Airgap key partition is
attached.**
Another stick made from the Lute Airgap image is plugged in, perhaps an
old key stick now used for transfers. Lute Airgap cannot tell which is its
own, so it opens neither. Unplug every stick but the key stick and start
again. To use an old key stick for transfers, format it first.

## Reading the screen

**The text is too small or too large.**
Press **F2** to change the size. It works on every screen, including the
one asking for your passphrase.

## The transfer stick

**The transfer stick is not found.**
It must be formatted as FAT32 or exFAT, which is how sticks are sold.
Unplug it, plug it in again, wait a few seconds and choose **Look again**.

**"No requests to sign".**
The request file must be on the transfer stick, in the `lute-airgap`
folder, with a name like `lute-k3m9x2pq7h.json`. In Lute, choose **Save
request** again and choose that folder.

**Lute shows "Download request" instead of "Save request".**
The browser does not let websites save into a folder, so Lute downloads
the request and you move it to the stick yourself. Lute also cannot then
delete the signed file afterwards; delete it yourself, or on the offline
computer under **Device** > **Signed requests**.

Lute works best in Chrome. In Brave, this is turned off by default: type
`brave://flags/#file-system-access-api` in the address bar, set **File
System Access API** to _Enabled_, and restart Brave when asked.

**Lute says the request has not been signed yet.**
The file Lute found still has its original name, without `.signed`. Take
the transfer stick to the offline computer and sign it there first.

**Lute says the file is for a different request.**
Each file belongs to one request. Choose the one whose name matches the
request Lute shows, ending in `.signed.json`. If you canceled in Lute in
the meantime, start the transaction again.

**Lute says the request has expired.**
A request is valid for about 45 minutes. Start the transaction again in
Lute. Nothing is lost.

## Signing with the stick

**I am asked for a six-digit code.**
Lute Airgap saw a keyboard it cannot tell apart from a USB stick. Type the
code shown on the screen. [Staying safe](safety.md#on-the-stick-the-code) explains why,
and how to avoid being asked.

**It says a transaction will not be signed.**
The request asks for a signature from an account whose key is not on this
stick. Check that you chose the right account in Lute.

## Updating the stick

**"No update found".**
The file `lute-airgap-stick-update-<version>.tar` must be in the `lute-airgap`
folder of the transfer stick, as downloaded. If your computer unpacked it
into a folder or into files ending in `.efi` and `.minisig`, those are not
used: delete them and copy the `.tar` file itself.

**It says the file is not a Lute Airgap update file.**
The download is incomplete or is not the update. Delete it and download
`lute-airgap-stick-update-<version>.tar` again.

**It says the signature does not match, or the update was not signed with
a Lute Airgap release key.**
Do not use that file. It was changed after it was published, damaged, or
did not come from Lute Airgap. Delete it and download the update again,
from another computer if you can.

**It says this stick already runs that version.**
There is nothing to do: the stick is up to date. Lute Airgap does not go
back to older versions.

**The computer does not start after an update.**
Choose the stick from the boot menu again. If it still does not start,
make a new key stick from the latest image and restore your accounts from
their recovery phrases.

## Setting up a phone

**"This phone keeps keys in software only".**
Lute Airgap ties your keys to the phone's secure hardware, and this phone
has none that Android will use. Choose another phone: any recent one has
it.

**`dpm set-device-owner` says there are already accounts on the device.**
Android lets an app own the phone only while no account of any kind has
been added. Remove every account in **Settings** > **Passwords & accounts**
(or **Accounts**), or reset the phone again and skip every account during
setup.

Some phones sold by mobile carriers add an account that is not listed
there. `adb shell dumpsys account` lists every account and the app it
belongs to. Removing that app for the current user, with
`adb shell pm uninstall --user 0 <app>`, usually lets the command
succeed; a factory reset brings the app back. If that is not possible,
use the phone with a plain install, or choose another phone.

**`dpm set-device-owner` says the phone already has a device owner or
users.**
The phone is managed by an organization, or has a second user or a work
profile. Remove them, or reset the phone and start again.

**The app is not installed: Android says it conflicts with an existing
package.**
Another copy of Lute Airgap, signed with a different key, is already on
the phone. That copy did not come from this project. Reset the phone
before using it for your keys.

**The certificate or release key on the Device page does not match.**
This is not the official app. Do not use it: reset the phone and install
a download you have checked
([how](set-up-the-phone.md#_1-download-the-app)).

## Using the phone

**The keys stay locked, and the Unlock screen says the phone is not
offline.**
Airplane mode is off, or the phone is connected to a network: Wi-Fi can
be turned back on while airplane mode is on. Tap **Turn on airplane mode**
or **Turn off Wi-Fi and mobile data**, change the setting, and come back.

**The keys stay locked because USB or wireless debugging is on.**
A computer allowed to debug the phone can read the screen and tap for
you. Turn off **USB debugging** and **Wireless debugging** in
**Settings** > **System** > **Developer options**, then Developer options
itself.

**The keys stay locked because of an accessibility service.**
An accessibility service can read the screen and tap for you, so Lute
Airgap does not open your keys while one that you installed is on. The
Unlock screen names it after you type your passphrase. One that came with
the phone, such as a screen reader, only brings a warning.
Turn it off in **Settings** > **Accessibility**, or uninstall the app it
belongs to.

**The Device page says "Not fully locked down" or "Not pinned".**
Close Lute Airgap and open it again: it locks the phone down every time
it starts.

**Lute cannot start the camera.**
Allow the camera for Lute when the browser asks, or in the browser's
settings for Lute. If the computer has no camera, plug in a webcam, or use
the stick instead.

**A code will not read.**
Tap **Slower** under the code, on whichever screen shows it. Turn the
other screen's brightness up, avoid reflections, and hold the two about
20 to 30 cm (8 to 12 inches) apart, so that the whole code is in view.
The progress under the camera picture shows how much has been read; it
does not start over if you move away for a moment.

**Lute says the code is for a different request.**
Each code belongs to one request; this one may be from a request already
sent. In Lute, go **Back** to the first step and let the phone read the
code there, sign, then scan the code the phone shows.

**Lute says the code has not been signed.**
Sign on the phone first: Lute needs the code the phone shows after you
slide to sign, not the one it showed you.

**"That QR code is not from Lute."**
The phone is reading some other code. Point it at the code on Lute's
signing screen.

**"Nothing in this request can be signed here".**
None of the accounts in the request has its key on this phone. Check
that you chose the right account in Lute.

**The phone locks itself while I am reading.**
The keys lock after 5 minutes without a touch. To allow longer, open
**Device**, then the cog at the top right, and choose 10 minutes.

## Updating the phone

**The update file is not shown when I choose it.**
Tap **Choose the update file** first, and plug the stick in after that:
a locked-down phone does not read a stick plugged in earlier. The stick
must be formatted as FAT32 or exFAT, as sticks are sold. The phone needs
the file `lute-airgap-android-update-<version>.tar`, as downloaded, not the
`.apk`.

**It says the file is not a Lute Airgap update file.**
The download is incomplete, or is not the phone's update: the stick's
update, `lute-airgap-stick-update-<version>.tar`, is refused too. Download
`lute-airgap-android-update-<version>.tar` again.

**It says the signature does not match, or the update was not signed with
a Lute Airgap release key.**
Do not use that file. It was changed after it was published, damaged, or
did not come from Lute Airgap. Delete it and download the update again,
from another computer if you can.

**It says that version is already running.**
There is nothing to do: the app is up to date. Lute Airgap does not go
back to older versions.

**Android does not ask to install the update (plain install).**
Allow Lute Airgap to install apps when Android asks, or in **Settings** >
**Apps** > **Lute Airgap** > **Install unknown apps**, and try again.

## Passphrase and recovery

**I forgot my passphrase.**
There is no way to reset it. Make a new key stick and choose **Restore an
account** for each account, using its recovery phrase. On a phone,
reset the phone, set it up again and tap **Restore** for each account.

**I lost the key stick, or the phone.**
Your funds are still on the blockchain. Make a new key stick, or set up a
phone, and restore each account from its recovery phrase. If you think
someone else may have the device and could guess your passphrase, move the
funds to a newly created account.

**Restoring shows a different address from the one I expect.**
The same 25 words give a different address for each kind of key. Cancel,
and restore again as the other kind (Falcon25 or Algo25). A 24-word
phrase is always _HD_: restoring it starts at the phrase's first
account, and **Next account** (an arrow on the phone) moves to the
others. Ledger recovery phrases are not supported. Lute shows each HD
account's path, such as
`44'/283'/2'/0/0`: the account number is the third number (here 2).
Restore only phrases that Lute Airgap made; see
[Staying safe](safety.md#what-it-cannot-protect-you-from).

**I lost my recovery phrase but still have the device.**
While you can still unlock it, open **Accounts**, choose the account, then
**Show recovery phrase**, and write it down again.

## Other questions

**Can I keep using the offline computer for other things?**
Yes. Lute Airgap runs from the stick and from memory and cannot access the
computer's own disk. A computer used for nothing else is still the safer
choice.

**The offline computer has Wi-Fi. Is that a problem?**
No. Lute Airgap contains no software able to operate network hardware of
any kind, and checks at every start that none is active.

**Can I use my everyday phone?**
No. A phone that goes online, holds your accounts and runs other apps is
exactly what Lute Airgap exists to keep your keys away from. Use a phone
kept for nothing else.

**Why is the app not in Google Play?**
So that no store, and no one who controls one, stands between the
project's release and your phone. Every release is signed, and the app
checks every update itself.

**Is the transfer stick dangerous?**
It only ever holds public information and signatures. Whatever is on it,
Lute Airgap shows you each transaction itself and signs nothing you have
not agreed to on its own screen.
