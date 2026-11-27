# Real Mouse Tracker

A top-down orange mousepad with a black honeycomb gaming mouse that mirrors your **real** mouse, even while a game has focus.

## Use
1. Download `RealMouseTracker.exe` and double-click it (Windows 10/11, 64-bit).
2. Your browser opens the visualiser at `http://127.0.0.1:8765/`. Tracking starts on its own.
3. For streaming, add that URL as an OBS **Browser Source**.

It reads Windows **Raw Input** (true sensor counts, including when a game locks the cursor), plus all 5 buttons and the wheel. It only listens on 127.0.0.1 and doesn't inject or change any input.

Settings (⚙): sensitivity, smoothing, size, tilt, auto-calibrate (press C, then sweep your mouse across your pad). Press R to recentre.

## Mouse cam for streaming
- **OBS:** add a *Browser Source* with URL `http://127.0.0.1:8765/#stream` (stream mode hides the HUD). In ⚙ choose **Transparent** or **Green screen** as the background.
- **Your own mouse and pad:** put `mouse.png` (a top-down photo of your mouse, ideally with a transparent background) and/or `pad.png` next to the exe, or upload them in ⚙. Clicks light up on the photo.
- Press **H** to show or hide the overlays.

## Build
```
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w" -o RealMouseTracker.exe .
```
No third-party dependencies. `web.html` is embedded into the exe.
