# Third-Party Notices

ZK Attendance Admin Recovery is distributed under the MIT License (see [LICENSE](LICENSE)).
A single release build links the Go packages below. This file reproduces their copyright lines and
license terms, as those licenses require for binary distributions.

Every module listed here is permissive (MIT or BSD-3-Clause) and grants the same rights as the MIT
License above. Nothing in this list restricts commercial use, modification, or redistribution.

## Modules linked into the executable

| Module | Version | License |
| --- | --- | --- |
| github.com/dustin/go-humanize | v1.1.0 | MIT |
| github.com/lxn/walk | v0.0.0-20210112085537-c389da54e794 | BSD-3-Clause |
| github.com/lxn/win | v0.0.0-20210218163916-a377121e959e | BSD-3-Clause |
| github.com/mattn/go-isatty | v0.0.24 | MIT |
| github.com/ncruces/go-strftime | v1.1.0 | MIT |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause |
| go.bug.st/serial | v1.8.0 | BSD-3-Clause |
| golang.org/x/sys | v0.49.0 | BSD-3-Clause |
| golang.org/x/text | v0.30.0 | BSD-3-Clause |
| gopkg.in/Knetic/govaluate.v3 | v3.0.0 | MIT |
| modernc.org/libc | v1.80.1 | BSD-3-Clause |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause |
| modernc.org/memory | v1.12.1 | BSD-3-Clause |
| modernc.org/sqlite | v1.60.1 | BSD-3-Clause |

The Go runtime and standard library are covered by the Go Authors' BSD-3-Clause license
(copyright 2009 The Go Authors).

## MIT-licensed components

gopkg.in/Knetic/govaluate.v3 — Copyright (c) 2014-2016 George Lester<br>
github.com/mattn/go-isatty — Copyright (c) Yasuhiro MATSUMOTO &lt;mattn.jp@gmail.com&gt;<br>
github.com/ncruces/go-strftime — Copyright (c) 2024 Nicolas Cruces<br>
github.com/dustin/go-humanize — Copyright (c) 2005-2008 Dustin Sallings &lt;dustin@spy.net&gt;

```text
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

## BSD-3-Clause components

github.com/lxn/walk — Copyright (c) 2010 The Walk Authors. All rights reserved.<br>
github.com/lxn/win — Copyright (c) 2010 The win Authors. All rights reserved.<br>
go.bug.st/serial — Copyright (c) 2014-2026 Cristian Maglie. All rights reserved.<br>
golang.org/x/sys, golang.org/x/text — Copyright 2009 The Go Authors.<br>
github.com/remyoudompheng/bigfft — Copyright (c) 2012 The Go Authors. All rights reserved.<br>
modernc.org/libc — Copyright (c) 2017 The Libc Authors. All rights reserved.<br>
modernc.org/mathutil — Copyright (c) 2014 The mathutil Authors. All rights reserved.<br>
modernc.org/memory — Copyright (c) 2017 The Memory Authors. All rights reserved.<br>
modernc.org/sqlite — Copyright (c) 2017 The Sqlite Authors. All rights reserved.

```text
Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this
   list of conditions and the following disclaimer.
2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution.
3. Neither the name of the copyright holder nor the names of its contributors
   may be used to endorse or promote products derived from this software
   without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE
LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR
CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF
SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS
INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN
CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE)
ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
POSSIBILITY OF SUCH DAMAGE.
```

## Embedded third-party code

`modernc.org/sqlite` and `modernc.org/libc` embed further third-party code. Their notices are kept
in the modules as `LICENSE-3RD-PARTY.md`, and the SQLite engine inside `modernc.org/sqlite` is
dedicated to the public domain by its authors (`LICENSE-SQLITE` in that module).

## Protocol references

The device protocol in `internal/zk` was reimplemented in Go from the published ZKTeco SDK
(`commpro.c`) and from packet captures of a real terminal. No source files from
[`pyzk`](https://github.com/kurenai-ryu/pyzk) are vendored, linked or converted into this repository;
that project is GPL-2.0 and was used only as documentation and as a cross-check for constants,
offsets and expected values.

## Embedded fonts

`internal/ui/assets/Vazirmatn-Regular.ttf` and `Vazirmatn-Bold.ttf` are the Vazirmatn typeface — the
current release of the Vazir family — Copyright 2015 The Vazirmatn Project Authors
(https://github.com/rastikerdar/vazirmatn), licensed under the SIL Open Font License, Version 1.1.
The full license text ships as `internal/ui/assets/OFL.txt` and, in a release, as `OFL-Vazirmatn.txt`
next to the executable. The two faces are compiled into the binary and registered with GDI at
runtime; nothing is installed into the system font folder.

## Trademarks

ZKTeco is a trademark of its owner. This tool is independent and is not affiliated with or endorsed
by ZKTeco. Use it only on devices you own or are contracted to administer.
