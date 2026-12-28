# Running notus-swap without systemd (Windows, macOS)

The main [install guide](install.md) is for Linux with systemd. On Windows and macOS, and on Linux without systemd, notus-swap runs llama-swap itself and restarts itself. This guide covers that setup.

## How it works

- **llama-swap.** When notus-swap starts, it starts llama-swap on the address in `-upstream` (`127.0.0.1:8081` by default), with `-config`, `-listen` and `-watch-config`. If a llama-swap started from the same binary is already running, notus-swap uses that one instead.
- **Stopping.** Stopping notus-swap with Ctrl-C, or by closing its window, stops llama-swap and the models it loaded.
- **Restarting.** The Restart button, an update and a roll back restart notus-swap but leave llama-swap running, so loaded models stay loaded. When notus-swap starts, it starts a copy of itself and waits. When that copy asks for a restart, notus-swap starts it again. This does the job that systemd's `Restart=always` does on Linux.
- **The Settings page's llama-swap buttons** (Start, Stop, Restart) start and stop that llama-swap program. On Windows, stopping llama-swap ends it and its model servers at once, because Windows has no gentle way to ask a console program to stop. Model servers keep no state, so nothing is lost.

## What is measured on each system

| | Linux | Windows | macOS |
| --- | --- | --- | --- |
| NVIDIA GPUs (through `nvidia-smi`) | yes | yes | no |
| AMD GPUs | yes | no | no |
| CPU power and the system power estimate | yes | Windows 11, on most CPUs | no |
| CPU clock speed | yes | yes | no |
| CPU temperature | yes | while MSI Afterburner runs, with CPU temperature turned on under Monitoring | no |
| RAM | yes | yes | no |

Requests, speeds, the config editor and updates work on all three. Energy per request needs a GPU power reading.

## Install on Windows

These steps assume llama-swap is in `C:\llama-swap`, with `llama-swap.exe` and `config.yaml`. Any folder works.

1. Download `notus-swap-windows-amd64.exe` from the [latest release](https://github.com/wispborne/notus-swap/releases/latest). Save it in `C:\llama-swap` as `notus-swap.exe`.
2. Stop llama-swap if it is running. notus-swap takes over its port, 8080, and starts llama-swap on 8081.
3. Make `C:\llama-swap\start-notus-swap.bat`:

   ```bat
   @echo off
   cd /d "%~dp0"
   "%~dp0notus-swap.exe" -listen 0.0.0.0:8080 -db "%~dp0notus-swap.db" -llama-swap-config "%~dp0config.yaml"
   pause
   ```

4. Run it. Windows may ask whether notus-swap can use the network. Allow it on private networks only.
5. Open http://localhost:8080/notus/.

Clients keep using port 8080. llama-swap's own UI is still at http://localhost:8080/ui/.

To set other settings, add `set` lines before the line that starts `notus-swap.exe`, such as `set NOTUS_LLAMA_CPP_DIR=C:\llama.cpp`. Don't put quotes around the value, or they become part of it. The settings are listed in the [README](../README.md#running). Where updates come from can also be set on the Settings page, with "Change update source".

## Run in the background on Windows

Add `-tray` to the `notus-swap.exe` line in `start-notus-swap.bat`, and delete the `pause` line:

```bat
@echo off
cd /d "%~dp0"
"%~dp0notus-swap.exe" -tray -listen 0.0.0.0:8080 -db "%~dp0notus-swap.db" -llama-swap-config "%~dp0config.yaml"
```

The window closes, and notus-swap's icon appears in the notification area, by the clock. Windows may put it behind the `^` arrow; drag it out to keep it in view. Double-click the icon to open notus-swap. Right-click it for a menu:

- **Open notus-swap** opens its page in your browser.
- **Start with Windows** turns starting at sign-in on or off.
- **Exit** stops notus-swap, llama-swap and the models it loaded.

There is no window to read, so notus-swap's and llama-swap's output goes to `notus-swap.log`, next to `notus-swap.exe`. At 5 MB it is renamed to `notus-swap.log.old` and a new one is started. If notus-swap stops because of an error, a message box shows the error.

On Windows 11 24H2 and later, double-clicking `notus-swap.exe` runs it in the background too, with default settings.

### Start with Windows

Turn it on in the icon's menu, or in the Settings page under Startup. notus-swap then starts in the background when you sign in. It doesn't start before someone signs in. Turning it off on Task Manager's Startup page works too.

It starts with the folder, flags and settings it last ran with. To change them, exit notus-swap, edit `start-notus-swap.bat`, and run it once. They are kept in `notus-swap.exe.startup.json`. This includes variables that start with `NOTUS_` or `GITEA_`, and `GITHUB_TOKEN`, so the file can contain a token. Other `set` lines, such as `CUDA_VISIBLE_DEVICES`, are not kept. Set those in Windows' own "Edit environment variables for your account".

On versions before Windows 11 24H2, a console window shows for a moment at sign-in.

## Let notus-swap update llama.cpp on Windows

This works as on Linux (see step 8 of the [install guide](install.md)), with these differences:

- `current` is a junction, which is Windows' kind of folder link. Making one needs no admin rights. If you already have a `current` junction, notus-swap uses it. To make one by hand: `mklink /J current llama-b11146-bin-win-cuda-12.4-x64`.
- Flavors start with `win-`, such as `win-cuda-12.4-x64`, `win-vulkan-x64`, `win-rocm-10.0-x64` or `win-cpu-x64`.
- CUDA builds need the CUDA runtime. notus-swap downloads it too and puts its files in the build's folder.
- llama-swap's `config.yaml` starts models from `current`, such as `C:/llama.cpp/current/llama-server.exe`.

## Show this server on another notus-swap

Another notus-swap can show this one, added on its Settings page under Servers. That server calls this one's port directly, so Windows Firewall must let it in. In PowerShell as administrator, with the other server's address:

```powershell
New-NetFirewallRule -DisplayName "notus-swap" -Direction Inbound -Protocol TCP -LocalPort 8080 -RemoteAddress 192.168.1.10 -Action Allow
```

Limiting the rule to that one address means only that server can reach this one. Everyone else reaches it through that server.

Give this computer an address that doesn't change, such as a DHCP reservation on your router or a name in your local DNS. If the address does change, edit it under Servers on the other server.

A computer that sleeps shows as "Asleep or off" on the other server, and its pages come back by themselves once it wakes.

## Sleep on Windows

Windows doesn't count a request from another computer as activity, so it can go to sleep in the middle of one. notus-swap stops that: while a request is in flight, it asks Windows to stay awake (`SetThreadExecutionState` with `ES_SYSTEM_REQUIRED`). Once no request has been in flight for 5 seconds, it lets Windows sleep again as usual. The screen can still turn off. notus-swap logs one line when it starts keeping the computer awake and one when it stops.

Only requests that aren't GET or HEAD count, such as inference calls. Pages and log streams left open in a browser don't keep the computer awake.

It is off by default. Turn it on in the Settings page, under Keep awake. To check it, run this in PowerShell as administrator while a request is running. notus-swap should be listed under SYSTEM, and gone once the request ends:

```powershell
powercfg /requests
```

Waking a computer that is already asleep is not part of this. A request sent to a sleeping computer gets no answer.

## Settings for this setup

| Flag | Env variable | Default | What it does |
| --- | --- | --- | --- |
| `-llama-swap-service` | `NOTUS_LLAMA_SWAP_SERVICE` | `systemd` on Linux, `process` elsewhere | `process`: notus-swap runs llama-swap. `systemd`: systemd runs it. `none`: notus-swap doesn't start or stop it. |
| `-tray` | | off | Windows only. Run in the background, with an icon in the notification area. |
| `-llama-swap-args` | `NOTUS_LLAMA_SWAP_ARGS` | `-watch-config` | More arguments for llama-swap, after `-config` and `-listen`. |
| | `NOTUS_SUPERVISE` | on | Set to `0` when something else restarts notus-swap, such as a service manager. Then the Restart button and updates only stop notus-swap. |

`process` needs `-llama-swap-config`. The binary is looked for next to the config unless `-llama-swap-bin` is set.
