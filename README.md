# Real Mouse Tracker

A native Windows "mouse cam" for streamers who don't have a camera. A big orange mousepad with your mouse on it, seen from above, follows your real mouse while you game. No browser needed.

## Use
1. Put `RealMouseTracker.exe` in a folder. Optionally put a top-down `mouse.png` of your own mouse (transparent background) next to it.
2. Run it. Drag the window anywhere. **Right-click** it for settings.
3. In OBS, add a **Window Capture** of "Real Mouse Tracker" (capture method: *Windows 10 (1903 and up)*). Set Background to **Green screen** and add a *Chroma Key* filter.

## Settings (right-click)
- **Mouse DPI**: set it to your mouse's real DPI. Movement is converted counts → mm → pixels, so the visual moves exactly as far across the pad as your hand does. Fine-tune with `[` and `]` (±50).
- **Mousepad size**: XL Square 490×420, 450×400, 360×300, 900×400 desk mat.
- **Window size**, **Mouse size** (real / 1.25× / 1.5× / 2×), **Background** (transparent / green / black), **Smoothing**, **Show DPI badge**, **Always on top**, **Recentre** (`R`), **Exit** (`Esc`).

Settings are saved to `config.json` next to the exe.

## How it works
Windows Raw Input (`RIDEV_INPUTSINK`) gives true sensor counts even when a game has focus and locks the cursor. It only reads input and never changes or injects anything. Everything is drawn in software into a per-pixel-alpha layered window.

## Build
```
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H windowsgui" -o RealMouseTracker.exe .
# bake ./mouse.png into the exe:
GOOS=windows GOARCH=amd64 go build -tags custom -ldflags "-s -w -H windowsgui" -o RealMouseTracker.exe .
```
No third-party dependencies.
