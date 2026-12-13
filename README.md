# ZK Attendance Admin Recovery

ZK Attendance Admin Recovery is a native Windows application for regaining administrator access to a ZKTeco terminal whose administrator password has been lost. It connects over TCP/IP, RS232/RS485 or the ZKTeco USB client, reads the terminal's user table, and either promotes an existing user to administrator or creates a new administrator with a numeric PIN — the two routes back into a locked menu that do not require a factory reset. It supports both user-record layouts used by this firmware family (28 and 72 bytes), reads and writes Persian names stored in Windows-1256, and verifies every write by re-reading it, so firmware that acknowledges a packet and then discards it is reported as a failure rather than a success.

Beyond recovery, the tool covers routine user and attendance management. The user table can be searched, sorted, edited, backed up to JSON, restored, and imported in bulk from CSV or JSON; users can be deleted with confirmation; fingerprint templates can be saved and moved to another terminal of the same family; and device information, clock settings, connection profiles and a restart command are built in. Attendance can be reviewed per user or as a "present now" summary, exported to CSV, and the log can be archived and cleared in one confirmed step. Every write is preceded by a JSON backup next to the executable, destructive actions name the user they affect, and writes run inside the device's disable/enable window so a terminal is never left locked.

<p align="center">
  <img src="img/screenshot.png" alt="ZK Attendance Admin Recovery connected to a ZKTeco terminal: the user table, the user management tabs and the protocol log" width="900">
</p>

## Technologies

- **Go 1.26**, compiled with `CGO_ENABLED=0` into one self-contained Windows executable.
- **lxn/walk** for the native Win32 interface (Common Controls v6 and DPI awareness through an embedded manifest); no Electron, no web view, no installer.
- **go.bug.st/serial** for RS232/RS485 ports and the ZKTeco USB virtual COM port.
- **modernc.org/sqlite** (pure Go) for the local connection-profile database.
- **golang.org/x/text** for Windows-1256 name encoding and decoding.
- The device protocol lives in `internal/zk` and is implemented from the `pyzk` reference: TCP framing (`50 50 82 7D` + length), the SDK checksum, comm-key derivation, the reply-id sequence, and the 28/72-byte user and 8/16/40-byte attendance record layouts.

## Languages

The interface runs in English and Persian. Switch it under **View → Language**; the choice is stored
in `profiles.db` and the program restarts itself to apply it. `-lang fa` or `-lang en` on the command
line forces a language for one run, which is what a shortcut pinned to one language wants.

Persian text is set in **Vazirmatn**, the current release of the Vazir family. Both faces are compiled
into the executable and registered with GDI from memory, so nothing is installed on the machine and the
program stays a single file. The font license ships as `internal/ui/assets/OFL.txt`, and the build copies
it next to the exe.

Every interface string is wrapped in `T(...)`, and Persian lives in `internal/i18n/fa.go`, keyed by the
English source text: add a line there and the label translates itself, with no other change. A missing
key falls back to English rather than showing a blank control. The reading direction is right-to-left;
the composition itself stays left-to-right, because the Windows tab control clips its headers when the
whole form is mirrored.

## Build and test

```powershell
go build -ldflags "-H windowsgui -s -w" -o zk-attendance-admin-recovery.exe ./cmd/zkadmin
go test ./...
```

`build.bat` does the same and writes `dist\zk-attendance-admin-recovery.exe`; it checks Go 1.26+, the manifest resource and module dependencies first. The manifest (`cmd/zkadmin/zkadmin.manifest`) supplies tooltips, visual styles and DPI awareness — without it the window fails to open. Regenerate `rsrc.syso` after editing it:

```powershell
go run github.com/akavel/rsrc@latest -manifest cmd/zkadmin/zkadmin.manifest -arch amd64 -o cmd/zkadmin/rsrc.syso
```

## Quick start

1. Start the app, choose the transport, and enter the connection details. For TCP/IP the default port is `4370`; the comm key is usually `0`.
2. Press **Connect**, select a user, and either promote it to administrator or open the **Create user** tab to add a new administrator with a PIN.
3. Test on the terminal immediately: press **M/OK**, enter the user ID, then the PIN.

The **Connection** picker offers TCP/IP, **Serial port** (a COM port and baud rate, 115200 by default, for RS232 and RS485 wiring) and **USB** (a terminal exposed as a virtual COM port by the ZKTeco driver, found by vendor id `1B55` at connect time).

## Safety and verification

- Every write starts with a JSON backup next to the executable (`users-<serial>-<timestamp>.json`). If the backup cannot be written, nothing is sent to the device. Passwords are never stored, only `passwordSet`.
- A confirmation dialog names the affected user and the backup path before anything is written.
- Records are re-read from the device before edit, delete and promote, so a stale table cannot overwrite or remove the wrong person.
- Writes are wrapped in `CMD_DISABLEDEVICE` … `CMD_ENABLEDEVICE`, and the enable is sent on the error path too.
- Every write is verified by reading it back. Some firmware accepts a record and silently drops it; that is reported as a failure.

## Test without hardware

```powershell
go run ./cmd/fakedev -port 4370 -users 72
```

Connect the app to `127.0.0.1:4370`. The fake keeps its table in memory, keys records on UID, ignores records of the wrong size, and requires a comm key with `-key N`. Some antivirus products flag the fake-device binary (an unsigned Go program that opens a listening socket); it is only a test double. The automated tests run in-process and need no device: `go test ./...`.

## Compatibility and field testing

Verified on a real terminal (ZMM220_TFT platform, firmware `Ver 6.60 May 14 2018`, 209 users): connecting with comm key 0, reading serial, firmware and the full user table, and correct decoding of Persian names stored as Windows-1256.

Not yet verified on hardware: the serial and USB transports (their framing has not been captured from a terminal), the write path for promote/create/edit/delete (exercised against the fake device only), the 28-byte record layout, and whether the keypad menu accepts the written PIN. UDP is not used: every terminal that answers on 4370 answers on TCP.

## Limitations

- The firmware erases the **whole** attendance log; there is no range delete and attendance cannot be uploaded back. The app archives two CSV files before clearing.
- Attendance has no per-user query. The whole log is read once per session, which can take a minute on a busy terminal.
- No ADMS/push server support, and no photos or face templates: this firmware family does not expose them over the SDK.
- Backups and `profiles.db` are written next to the executable. In a read-only folder such as `Program Files` backups fail — and a failed backup blocks the write — so run the app from a writable folder.
- The window is laid out for screens about 900 px tall. On a 1366×768 laptop it is clamped to the work area; hide the protocol log (**View → Protocol log**) to bring the lower panels into view.
- Only one terminal per serial link; RS485 device-id addressing is not implemented.

## Requirements

- Windows 10 or 11, 64-bit.
- Network access to TCP port 4370, a COM port, or the ZKTeco USB driver for the USB transport.
- No installer, runtime, .NET, Java or internet connection. No Windows administrator rights are required.

## License

MIT — see [LICENSE](LICENSE). Use, modify, redistribute and sell it freely, including in closed-source
products; the only condition is that the copyright notice and the license text stay with every copy.
Third-party components and their notices are listed in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md),
which ships next to the executable in a release.

If you publish a modified build, keeping the author's name in the About box is appreciated, though the
license does not require it. The name "ZKTeco" and any terminal firmware mentioned here belong to their
owners; this project is an independent tool and is not affiliated with or endorsed by ZKTeco.

## Author

Developed by **Arash Mehrani** — [github.com/arashmehrani](https://github.com/arashmehrani)

Version 1.0.0.
