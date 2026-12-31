# The window people see when they open Skrin.dmg. Read by dmgbuild (see .github/workflows/mac.yml).
files = ["dist/Skrin.app"]
symlinks = {"Applications": "/Applications"}
icon = "macos/AppIcon.icns"
background = "builtin-arrow"
window_rect = ((200, 200), (640, 280))
icon_size = 128
icon_locations = {"Skrin.app": (140, 120), "Applications": (500, 120)}
hide_extensions = ["Skrin.app"]
