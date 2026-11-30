# Staying safe

Lute Airgap does a few things very thoroughly and leaves the rest to you.
This page says which is which, in plain terms. The full technical account
is the
[security model](https://github.com/GalaxyPay/lute-airgap/blob/main/technical/security-model.md).

## What it protects you from

- **A hacked everyday computer.** Viruses, a fake website, a bad browser
  extension: none of them can reach a key that is on another computer with
  no network. The most they can do is prepare a transaction you did not
  intend, and the offline screen shows you what it really says before you
  sign.
- **A lost or stolen key stick.** The keys on it are locked with your
  passphrase. A long passphrase of several random words makes guessing it
  impractical.
- **The offline computer going online by accident.** Lute Airgap contains
  no software able to operate a network card, Wi-Fi, Bluetooth or a mobile
  modem. It checks at every start, and refuses to open your keys if it
  finds a way onto a network.
- **Traces left behind.** It runs in memory only and cannot read or write
  the offline computer's own disk. When you power off, nothing remains.

## What it cannot protect you from

- **Signing without reading.** The offline screen is your one honest view
  of a transaction. If you press Enter without reading it, the protection
  is gone.
- **Someone who gets your recovery phrase.** The 25 words on paper are the
  account. Anyone who reads or photographs them can take the funds, with no
  stick and no passphrase.
- **Someone who tampers with the key stick or the offline computer** and
  hands it back to you. A changed stick could show you one thing and do
  another. See [Keep the stick under your control](#keep-the-stick-under-your-control).
- **Losing both the stick and the paper.** Then the account is gone. Nobody
  can recover it for you.
- **A weak passphrase**, if the stick is stolen.

## Six habits that matter

1. **Read the offline screen, every time.** Check who receives, how much,
   and on which network. If there is a red warning you do not understand,
   press Esc.
2. **Keep the recovery phrase on paper only.** Never photograph it, never
   type it into a phone or an online computer, never store it in the cloud.
3. **Never plug the key stick into a running computer.** It should only be
   in a computer that is starting up from it. A running, online computer
   could change what is on the stick.
4. **Use two sticks.** The key stick stays with the offline computer; only
   the transfer stick travels. This is the reason the transfer files are
   not kept on the key stick, convenient as that would be.
5. **Clear the transfer stick after each transaction.** A signed file that
   has not been sent yet can be sent by anyone who holds the stick, until
   it expires. Once sent, the file is still a record of your addresses
   and amounts. Lute deletes it when it reads it from the folder the
   request was saved to; otherwise, delete it yourself, or on the offline
   computer under **Device** > **Signed requests**.
6. **Get the image from the official releases page**, and check its
   signature ([how](make-the-stick.md)). Updates are checked by Lute
   Airgap itself.

## Keep the stick under your control

Lute Airgap is not a hardware wallet. A hardware wallet is a sealed device
built to resist being opened and altered; the key stick is an ordinary USB
stick, and anyone who has it for a while could change what is on it. Your
passphrase stops them reading your keys, but not from replacing the
software with a copy that steals your passphrase or signs something other
than what it shows you.

So keep the key stick under your control, as you would the recovery
phrase. If you have reason to believe it has been tampered with (it went
missing for a while, it was left with someone, or it behaves strangely),
do not use it again. Make a fresh stick from the
[official image](make-the-stick.md) and restore your accounts on it from
their recovery phrases. If you signed anything with the suspect stick, its
software could have hidden your keys in what it wrote to the transfer
stick: to be safe, move the funds to new accounts.

## The code

Usually you sign by pressing Enter, or by typing `yes` when a request has
warnings. Occasionally Lute Airgap asks you to type a six-digit code from
its screen instead.

A USB stick can be built to pretend it is also a keyboard, and "type"
commands by itself. Such a stick could press Enter. It cannot read the
screen, so it cannot type a code that only appears there.

Lute Airgap asks for the code when it sees something that could be such a
stick:

- a keyboard that appeared after you typed your passphrase, or
- a keyboard on the same USB device or hub as a storage stick.

There is usually an innocent explanation: you plugged in a keyboard late,
or your keyboard and the transfer stick share a hub. Typing the code is all
that is needed. To avoid being asked, plug your keyboard in before
starting, and plug the transfer stick straight into the computer.

If you are asked for a code and you did not plug in a keyboard, treat the
transfer stick as suspect and replace it.

## How much to trust it

Lute Airgap is new. It is open source and tested, but it has **not** been
reviewed by independent security experts. Start with small amounts.

If you find a security problem, please report it privately, following
Lute's
[security policy](https://github.com/GalaxyPay/lute/blob/main/SECURITY.md).
