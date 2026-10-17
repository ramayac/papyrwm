#!/bin/sh
set -e

GEOMETRY="${GEOMETRY:-1280x720x24}"
export DISPLAY=:0
TERM_REQUESTED=0
WS_PID=""

cleanup_children() {
    kill "$VNC_PID" 2>/dev/null || true
    if [ -n "$WS_PID" ]; then
        kill "$WS_PID" 2>/dev/null || true
    fi
    kill "$XVFB_PID" 2>/dev/null || true
}

on_term() {
    TERM_REQUESTED=1
    kill "$WM_PID" 2>/dev/null || true
    cleanup_children
}

# Start Xvfb
Xvfb :0 -screen 0 "$GEOMETRY" &
XVFB_PID=$!

# Wait for X server socket
for i in $(seq 1 50); do
    if [ -S /tmp/.X11-unix/X0 ]; then
        break
    fi
    sleep 0.1
done

# Set standard cursor to avoid "X" cursor hiding grab issues
xsetroot -cursor_name left_ptr 2>/dev/null || true

# Start PapyrWM in background
papyrwm --debug &
WM_PID=$!

# Start x11vnc without -localhost so container port publishing works
x11vnc -display :0 -forever -shared -nopw -rfbport 5900 &
VNC_PID=$!

# Start noVNC proxy if websockify and novnc files exist
if command -v websockify >/dev/null 2>&1 && [ -d /usr/share/novnc ]; then
    websockify --web /usr/share/novnc 6080 localhost:5900 &
    WS_PID=$!
fi

trap on_term INT TERM HUP

# Exit when papyrwm exits and preserve its status where practical.
WM_STATUS=0
wait "$WM_PID" || WM_STATUS=$?

cleanup_children
wait "$VNC_PID" 2>/dev/null || true
if [ -n "$WS_PID" ]; then
    wait "$WS_PID" 2>/dev/null || true
fi
wait "$XVFB_PID" 2>/dev/null || true

if [ "$TERM_REQUESTED" -ne 0 ] && [ "$WM_STATUS" -eq 0 ]; then
    exit 143
fi
exit "$WM_STATUS"
