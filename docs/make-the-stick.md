# Make the stick

This page takes you from two empty USB sticks to the Lute Airgap welcome
screen. No technical knowledge is needed. Allow about twenty minutes.

To keep your keys on an Android phone instead, see
[Set up a phone](set-up-the-phone.md). The stick is the stronger of the
two: [the home page](index.md#the-stick-or-the-phone) compares them.

## What you need

- **Two USB sticks.** Any size.
  - The **key stick** becomes Lute Airgap. Everything on it is erased.
  - The **transfer stick** carries files between your two computers. Use an
    ordinary stick as it comes from the shop; files already on it are safe.
- **A computer to use offline.** Any 64-bit PC from about 2012 on. An old
  laptop you no longer use is ideal. Nothing on it is changed: Lute Airgap
  does not touch its disk.
- **Your everyday computer**, with [Lute](https://lute.app).
- **Pen and paper.**

Label the two sticks. Mixing them up is harmless, but confusing.

## 1. Put Lute Airgap on the key stick

On your everyday computer:

1. Download `lute-airgap-stick-<version>.img` from the
   [releases page](https://github.com/GalaxyPay/lute-airgap/releases).
2. Download and open [balenaEtcher](https://etcher.balena.io/).
3. Choose **Flash from file** and pick `lute-airgap-stick-<version>.img`.
4. Choose **Select target** and pick the key stick. Check the name and size:
   the stick you pick is erased.
5. Choose **Flash** and wait until it says it is done.
6. Remove the stick. Windows may offer to format it; say **no**.

From now on, **never plug the key stick into a computer that is switched on
and running normally.** It should only ever be in a computer that is
starting up from it. [Staying safe](safety.md) explains why.

<details>
<summary>Checking the download (recommended)</summary>

Every release is signed with the Lute Airgap release key. Checking the
signature proves the image is the one the project published, not one
changed on the way or on your computer.

1. Install [minisign](https://jedisct1.github.io/minisign/).
2. Download `lute-airgap-stick-<version>.img.minisig` next to the image, and the public key
   [lute-airgap.pub](https://github.com/GalaxyPay/lute-airgap/blob/main/release/lute-airgap.pub).
3. Run `minisign -Vm lute-airgap-stick-<version>.img -p lute-airgap.pub`.

It must say **Signature and comment signature verified**, followed by
`lute-airgap-stick` and the version you meant to download. Anything else:
do not use the file.

Your everyday computer could in principle lie about the result, so if you
have a second computer, check there too.

</details>

## 2. Start the offline computer from the key stick

1. Switch the offline computer off completely.
2. Plug in the key stick.
3. Switch on and immediately press the key that opens the **boot menu**,
   several times. It depends on the maker:

   | Maker         | Key            |
   | ------------- | -------------- |
   | Dell          | F12            |
   | HP            | F9 (or Esc)    |
   | Lenovo        | F12 (or Enter) |
   | Acer          | F12            |
   | Asus          | F8 or Esc      |
   | MSI, Gigabyte | F11 or F12     |

4. Choose the USB stick from the list.

After a few seconds you see the Lute Airgap welcome screen. The top right
corner says **AIRGAP VERIFIED**.

If the computer starts normally instead, or shows a "security violation",
see [If something goes wrong](troubleshooting.md).

## 3. Find your way around

Everything is done with the keyboard:

- **Arrow keys** move, **Enter** chooses, **Esc** goes back.
- **F2** changes the text size, on any screen. Press it until the text is
  comfortable to read. The stick remembers your choice.
- **F9** locks, and **F10** powers off, from any screen.
- The bottom row of the screen always lists the keys you can press.

Next: [create your first account](user-guide.md).
