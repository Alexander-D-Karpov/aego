#!/bin/sh
# Firefox needs a clocked audio device even when Playwright mutes playback.
set -eu
runtime=$(mktemp -d /tmp/aego-pulse.XXXXXXXX)
export PULSE_RUNTIME_PATH="$runtime" PULSE_STATE_PATH="$runtime"
export PULSE_SERVER="unix:$runtime/native" PULSE_SINK=aego_ci PULSE_COOKIE="$runtime/cookie"

cleanup() {
    if [ -n "${pid:-}" ]; then
        kill "$pid" 2>/dev/null || :
        wait "$pid" || :
    fi
    rm -rf "$runtime"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

pulseaudio -n --daemonize=no --use-pid-file=no --exit-idle-time=-1 --disable-shm \
    -L "module-null-sink sink_name=$PULSE_SINK rate=48000 channels=2" \
    -L "module-native-protocol-unix socket=$runtime/native auth-cookie=$PULSE_COOKIE" \
    >"$runtime/log" 2>&1 &
pid=$!
for attempt in $(seq 1 100); do
    if [ -S "$runtime/native" ] && pactl list short sinks | grep -q "aego_ci.*module-null-sink"; then
        "$@"
        exit 0
    fi
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.05
done
cat "$runtime/log" >&2
echo "Failed to start the isolated CI audio device" >&2
exit 1
