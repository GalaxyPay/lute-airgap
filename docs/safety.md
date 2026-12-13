# Staying safe

Lute Airgap does a few things very thoroughly and leaves the rest to you.
This page says which is which, in plain terms. The full technical account
is the
[security model](https://github.com/GalaxyPay/lute-airgap/blob/main/technical/security-model.md).

## What it protects you from

- **A hacked everyday computer.** Viruses, a fake website, a bad browser
  extension: none of them can reach a key that is on another device, kept
  offline. The most they can do is prepare a transaction you did not
  intend, and the offline screen shows you what it really says before you
  sign.
- **A lost or stolen device.** The keys on the stick or the phone are
  locked with your passphrase. A long passphrase of several random words
  (at least 16 characters, not counting spaces) makes guessing it impractical.
- **The offline device going online by accident.**
  - The stick contains no software able to operate a network card, Wi-Fi,
    Bluetooth or a mobile modem. It checks at every start, and refuses to
    open your keys if it finds a way onto a network.
  - The phone app may not use a network itself, and keeps your keys locked
    while airplane mode is off or the phone is connected to any network.
    It cannot stop the phone itself from going online, though: that part
    is up to you ([see below](#the-phone)).
- **Traces left behind.** The stick runs in memory only and cannot read or
  write the offline computer's own disk; when you power off, nothing
  remains. The phone app keeps your keys encrypted, blocks screenshots, and
  uses its own keyboard, so no other keyboard app sees your passphrase or
  recovery words.

## What it cannot protect you from

- **Signing without reading.** The offline screen is your one honest view
  of a transaction. If you sign without reading it, the protection is
  gone.
- **Someone who gets your recovery phrase.** The words on paper are the
  account. Anyone who reads or photographs them can take the funds, with
  no device and no passphrase.
- **An account that started online.** Lute Airgap protects the accounts it
  creates. Typing in a recovery phrase made by an online wallet (Lute, Pera
  or any other) does not make that account safe: the phrase has already
  been on a device that goes online, which may have kept a copy. To protect
  those funds, create a new account on Lute Airgap and move the funds to
  it, or rekey the old account to it, so that only the new account's key
  can sign for it.
- **Someone who tampers with your offline device** and hands it back to
  you. A changed stick or phone could show you one thing and do another.
  See [Keep the device under your control](#keep-the-device-under-your-control).
- **A phone you let go online**, or that runs other apps beside Lute
  Airgap.
- **Losing both the device and the paper.** Then the account is gone.
  Nobody can recover it for you.
- **A weak passphrase**, if the device is stolen.

## Habits for both

1. **Read the offline screen, every time.** Check who receives, how much,
   and on which network. If there is a red warning you do not understand,
   reject the request.
2. **Keep the recovery phrase on paper only.** Never photograph it, never
   type it into a phone or computer that goes online, never store it in
   the cloud.
3. **Get Lute Airgap from the official releases page**, and check its
   signature ([stick](make-the-stick.md),
   [phone](set-up-the-phone.md#_1-download-the-app)). Updates are checked
   by Lute Airgap itself.

## The stick

1. **Never plug the key stick into a running computer.** It should only be
   in a computer that is starting up from it. A running, online computer
   could change what is on the stick.
2. **Use two sticks.** The key stick stays with the offline computer; only
   the transfer stick travels. This is the reason the transfer files are
   not kept on the key stick, convenient as that would be.
3. **Clear the transfer stick after each transaction.** A signed file that
   has not been sent yet can be sent by anyone who holds the stick, until
   it expires. Once sent, the file is still a record of your addresses
   and amounts. Lute deletes it when it reads it from the folder the
   request was saved to; otherwise, delete it yourself, or on the offline
   computer under **Device** > **Signed requests**.

## The phone

A phone is a general-purpose computer with radios, and Android will go
online whenever it is allowed to. Lute Airgap checks, and locks your keys
when the phone is not offline, but the phone stays offline only because
you keep it that way.

1. **Keep it offline.** No SIM card, airplane mode on, Wi-Fi and Bluetooth
   off. Never connect it to Wi-Fi, not even once: updates come on a USB
   stick, not over the internet.
2. **Lock it down** if you can ([how](set-up-the-phone.md#_2a-locked-down)).
   It then runs only Lute Airgap, and its radios and apps cannot be
   changed.
3. **Use it for nothing else.** No accounts, no other apps, no messages,
   no photos. On a plain install, every other app is software that could
   misbehave beside your keys.
4. **Check the app's certificate** after installing it, and the release
   key at each update ([how](set-up-the-phone.md#_3-check-that-the-app-is-genuine)).

## Keep the device under your control

Lute Airgap is not a hardware wallet. A hardware wallet is a sealed device
built to resist being opened and altered. The key stick is an ordinary USB
stick, and the phone an ordinary phone: anyone who has either for a while
could change what is on it. Your passphrase stops them reading your keys,
but not from replacing the software with a copy that steals your
passphrase or signs something other than what it shows you.

So keep the device under your control, as you would the recovery phrase.
If you have reason to believe it has been tampered with (it went missing
for a while, it was left with someone, or it behaves strangely), do not
use it again. Make a fresh stick from the
[official image](make-the-stick.md), or reset the phone and
[set it up again](set-up-the-phone.md), and restore your accounts from
their recovery phrases. If you signed anything with the suspect device,
its software could have hidden your keys in what it sent back to Lute: to
be safe, move the funds to new accounts.

## Confirming a signature

### On the stick: the code

Usually you sign by pressing Enter, or by typing `yes` when a request has
warnings. Occasionally the stick asks you to type a six-digit code from
its screen instead.

A USB stick can be built to pretend it is also a keyboard, and "type"
commands by itself. Such a stick could press Enter. It cannot read the
screen, so it cannot type a code that only appears there.

The stick asks for the code when it sees something that could be such a
stick:

- a keyboard that appeared after you typed your passphrase, or
- a keyboard on the same USB device or hub as a storage stick.

There is usually an innocent explanation: you plugged in a keyboard late,
or your keyboard and the transfer stick share a hub. Typing the code is all
that is needed. To avoid being asked, plug your keyboard in before
starting, and plug the transfer stick straight into the computer.

If you are asked for a code and you did not plug in a keyboard, treat the
transfer stick as suspect and replace it.

For the same reason, the stick asks for your passphrase again before it
restores an account, removes one, or lets it wait longer before locking
itself: a stick that types cannot know your passphrase.

### On the phone: the slide

The phone ignores USB keyboards and mice (on Android 10 and later), so it
needs no code. You sign by
dragging a slider all the way across, which a stray tap cannot do. The
slider only works once you have scrolled through every transaction, and a
red warning must be acknowledged first.

Other apps cannot sign for you. Taps are ignored while another app draws
over Lute Airgap's screen, and your keys stay locked while an
accessibility service that you installed, the kind of app that can tap
for you, is turned on,
or while USB or wireless debugging lets a computer do the same.

## How much to trust it

Lute Airgap is new. It is open source and tested, but it has **not** been
reviewed by independent security experts. Start with small amounts.

If you find a security problem, please report it privately, following
Lute's
[security policy](https://github.com/GalaxyPay/lute/blob/main/SECURITY.md).
