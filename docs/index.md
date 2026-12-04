---
layout: home

hero:
  name: Lute Airgap
  text: Cold storage for your Algorand keys
  tagline: Keep the keys to your Algorand accounts offline, on a computer started from a USB stick or on a phone kept for nothing else.
  image:
    src: /icon.svg
    alt: Lute's triskelion, drawn in asterisks
  actions:
    - theme: brand
      text: Make the stick
      link: /make-the-stick
    - theme: alt
      text: Set up a phone
      link: /set-up-the-phone

features:
  - title: Keys kept offline
    details: They are created on the offline device and stay there, locked with a passphrase you choose.
  - title: A second look at every transaction
    details: The offline screen shows exactly what you are signing, where an online attacker cannot change it.
  - title: Post-quantum cold storage
    details: Falcon-1024 accounts as well as classic ones, which hardware wallets do not yet support.
---

![The Lute Airgap unlock screen on a computer started from the stick, and in the phone app](/devices.svg)

Lute Airgap keeps the keys to your Algorand accounts on a device kept
offline, and signs transactions there. It works together with
[Lute](https://lute.app), the Algorand wallet, and comes in two forms:

- **A USB stick** that turns an ordinary PC into an offline computer. It
  **cannot go online**: the system on the stick has no networking code at
  all.
- **An app for an Android phone** kept for this alone. It **does not go
  online**, as long as the phone is set up and kept as
  [the phone guide](set-up-the-phone.md) describes.

## The idea

Whoever holds an account's key controls its funds. A key kept in a wallet
on your everyday computer is only as safe as that computer, and that
computer is online all day.

With Lute Airgap, the key lives on a second device that is kept offline.
That gap between the two is the "airgap". Your everyday computer prepares
a transaction; the offline device shows you exactly what it says and signs
it; only the signature travels back.

```text
  Everyday computer                          Offline device
  running Lute                               the stick, or the phone

  prepare a transaction  ── request ──────▶  read it on screen, sign it
  send it to the network ◀── signature ────  the key never leaves

        on a second USB stick, or as QR codes between the two screens
```

Even if your everyday computer is taken over completely, the worst it can
do is ask. The offline device shows you what is being asked, and nothing
is signed unless you agree.

## The stick or the phone?

|                         | The stick                                                                                   | The phone                                                                                                                                                                            |
| ----------------------- | ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Runs on**             | Any 64-bit PC from about 2012 on, started from the stick. The PC itself is not changed.     | An Android phone (Android 8 or later) used for nothing else. A Google Pixel running GrapheneOS, with no SIM card, is best.                                                           |
| **Staying offline**     | Cannot go online. The system has no way to drive a network card, Wi-Fi, Bluetooth or modem. | Does not go online. The app may not use a network, and keeps your keys locked while the phone is connected to one. Android itself could connect, so keeping it offline is up to you. |
| **Transactions travel** | On a second USB stick, carried between the computers.                                       | As animated QR codes, read by the camera on each side.                                                                                                                               |
| **Each signature**      | Starting the offline computer, and carrying the stick there and back.                       | Holding each screen up to the other's camera for a few seconds.                                                                                                                      |

**The stick is the stronger of the two.** A phone is a general-purpose
computer with radios built in; the app checks for networks and locks your
keys whenever it finds one, but it cannot make going online impossible the
way the stick does. Choose the phone for convenience, and the stick for
savings you want the most protection for. You can use both: the same
recovery phrase restores an account on either.

## What it gives you

- **Keys kept offline.** They are created on the offline device and stay
  there, locked with a passphrase you choose.
- **Post-quantum accounts in cold storage.** Lute Airgap supports
  Algorand's Falcon-1024 accounts, which hardware wallets do not yet, as
  well as classic accounts.
- **A second look at every transaction**, on a screen an online attacker
  cannot change.
- **Little or nothing to buy.** Two USB sticks and an old PC or laptop, or
  a spare Android phone.

## What it asks of you

- A few extra seconds for each transaction.
- Writing down a recovery phrase (24 or 25 words) for each account and keeping the
  paper safe. That paper is your backup.
- Keeping the device under your control. Neither the stick nor the phone
  is a hardware wallet: someone who has it for a while could tamper with
  it ([why](safety.md#keep-the-device-under-your-control)).
- For the phone: keeping it offline. Airplane mode on, no SIM card, nothing
  else installed.

It suits savings you move rarely. For everyday spending, an ordinary
account in Lute is more convenient.

## Start here

1. Choose a device, and set it up:
   - [Make the stick](make-the-stick.md), then [use it](user-guide.md).
   - [Set up a phone](set-up-the-phone.md), then [use it](use-the-phone.md).
2. [Staying safe](safety.md): what Lute Airgap protects you from, what it
   cannot, and the few habits that matter.
3. [If something goes wrong](troubleshooting.md).

Lute Airgap is new and has not yet been reviewed by independent security
experts. Please read [Staying safe](safety.md) before trusting it with
anything valuable.

Developers will find the source code, build instructions and technical
security model in the
[project repository](https://github.com/GalaxyPay/lute-airgap).
