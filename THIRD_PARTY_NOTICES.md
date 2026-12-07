# Third-party notices

Lute Airgap is [AGPL-3.0](LICENSE.md), except the npm package in
[js/](js/), which is [MIT](js/LICENSE). The stick image and the Android
app also contain the open-source software below, under its own licenses.

## The signer (stick and phone)

The Go program on the stick, and the Go core of the phone app
(`signer.aar`), link these modules. `go version -m` on the signer lists
them, with the exact versions, from the binary itself.

| Module                                       | License      | Copyright      |
| -------------------------------------------- | ------------ | -------------- |
| Go standard library and runtime              | BSD-3-Clause | The Go Authors |
| `golang.org/x/crypto`, `sys`, `term`, `text` | BSD-3-Clause | The Go Authors |
| `golang.org/x/mobile` (phone only)           | BSD-3-Clause | The Go Authors |
| `filippo.io/edwards25519`                    | BSD-3-Clause | The Go Authors |
| `github.com/google/go-querystring`           | BSD-3-Clause | Google         |
| `github.com/algorand/falcon`                 | MIT          | Falcon Project |
| `github.com/algorand/go-algorand-sdk/v2`     | MIT          | Algorand, llc  |
| `github.com/algorand/avm-abi`                | MIT          | Algorand, llc  |
| `github.com/algorand/go-codec/codec`         | MIT          | Ugorji Nwoke   |

The license texts are below.

## The stick image

| Component                        | License           | Source                                    |
| -------------------------------- | ----------------- | ----------------------------------------- |
| Linux kernel                     | GPL-2.0           | `lute-airgap-stick-sources-<version>.tar` |
| BusyBox                          | GPL-2.0           | the same file                             |
| GNU C Library (glibc)            | LGPL-2.1-or-later | the same file                             |
| The signer and the modules above | as above          | this repository                           |

Every release publishes `lute-airgap-stick-sources-<version>.tar` beside
the image: Buildroot's `legal-info` for that build, with the source of each
package, its license text, and the kernel and BusyBox configurations. The
image is built from this repository by `os/build.sh release`; its Buildroot
version is in `os/container-build.sh`.

## The Android app

Besides the signer, the app contains these libraries, all under the
[Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0). The
exact versions are in `android/app/build.gradle.kts`.

| Library                                                      | Copyright                                |
| ------------------------------------------------------------ | ---------------------------------------- |
| Jetpack Compose (UI, Material 3), AndroidX Activity, CameraX | The Android Open Source Project          |
| Kotlin standard library                                      | JetBrains s.r.o. and Kotlin contributors |
| ZXing core                                                   | ZXing authors                            |

## The npm package

`@galaxypay/lute-airgap` contains only its own code (MIT). The packages it
depends on are installed by npm under their own licenses.

## License texts

### BSD-3-Clause

Applies to the modules marked BSD-3-Clause above, each under its own
copyright line ("Copyright (c) 2009 The Go Authors", "Copyright (c) 2013
Google").

```
Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### MIT

Applies to the modules marked MIT above, each under its own copyright line
("Copyright (c) 2017-2020 Falcon Project", "Copyright (c) 2019 Algorand,
llc", "Copyright (c) 2022 Algorand, llc", "Copyright (c) 2012-2015 Ugorji
Nwoke").

```
Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
