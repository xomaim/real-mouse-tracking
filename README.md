# Real Mouse Tracker

A native Windows "mouse cam" for streamers who don't have a camera. A big mousepad seen from above, with your mouse on it, follows your **real** mouse while you game.

## First run: calibration
When you first open it, it asks you to play or move for 15 seconds the way you normally do in game. It measures how much of your pad you actually use, then sizes the pad and mouse to match. If you only use a small patch of your pad, the mouse looks big. If you sweep across the whole desk, it looks small. Run it again any time with `/calibrate`.

## Console (F8)
Click the window, press **F8**, and type:

| Command | What it does |
|---|---|
| `/mouse` / `/mouse <name>` | list or switch mouse skins |
| `/pad` / `/pad <name>` / `/pad #ff8800` | list or switch mousepads, or any colour |
| `/calibrate [sec]` | re-learn how much pad room you use |
| `/dpi <n>` | speed: higher = faster (1600 is 2× 800) |
| `/return off\|<ms>` | optional auto-recentre when still (off by default) |
| `/idle <ms>` | how long the sensor must be still before recentring (default 300) |
| `/mouselen <mm>` | real length of the current mouse |
| `/size mouse <x>` | mouse bigger or smaller: `1.5`, `+`, `-`, `reset` |
| `/size small\|medium\|large\|huge\|<px>` | window size |
| `/keyboard tkl\|60\|off` | live keyboard beside the pad (keys light up as you press them) |
| `/bungee on\|off` | mouse bungee with a cable that follows the mouse |
| `/hand <name>` / `/hand list` | real hand photo from `skins/hands` over the mouse |
| `/hand size <x>` / `/hand move <x> <y>` / `/hand reset` / `/hand off` | line the hand up |
| `/bg transparent\|green\|black` | background |
| `/smooth <0-0.9>` | smoothing (0 = instant) |
| `/top on\|off`, `/center`, `/reset`, `/skins`, `/exit` | |

Up and down arrows go through command history. Esc closes the console. Right-click the window for the same options in a menu. Drag the window to move it.

## Skins
`/skins` opens the folder. Drop in:
- `skins/mice/<name>.png`: a top-down photo with a transparent background, front of the mouse pointing up.
- `skins/pads/<name>.png`: a top-down pad image. Its shape sets the pad's aspect ratio.

The file name becomes the skin name (`/mouse <name>`).

> ⚠️ The keyboard shows every key you press. Turn it off (`/keyboard off`) before typing passwords on stream.

## OBS
Add a **Window Capture** of "Real Mouse Tracker" (method: *Windows 10 (1903 and up)*). Use `/bg green` and add a *Chroma Key* filter.

## How it works
Windows Raw Input (`RIDEV_INPUTSINK`) gives true sensor counts even when a game has focus and locks the cursor. It only reads input and never changes or injects anything. Drawing is software-rendered into a per-pixel-alpha layered window.

## Build
```
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H windowsgui" -o RealMouseTracker.exe .
# bake ./builtin/mice/*.png and ./builtin/pads/*.png in as built-in skins:
GOOS=windows GOARCH=amd64 go build -tags custom -ldflags "-s -w -H windowsgui" -o RealMouseTracker.exe .
```
No third-party dependencies.
