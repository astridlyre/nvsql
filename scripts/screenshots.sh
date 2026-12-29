#!/usr/bin/env bash
# Takes the pictures of the README, in light and dark, into docs/images. It opens the
# demo in a window of its own and types into it, so leave the keyboard alone for the
# half minute this takes: it stops if another window gets the focus.
#
# Needs Hyprland with a config in Lua, foot, wtype, grim and jq, and the server of `just test-db`.
#
#   scripts/screenshots.sh [--annotate]    opens each picture in satty afterwards
set -euo pipefail
cd "$(dirname "$0")/.."

annotate=${1:-}
[[ -z $annotate || $annotate == --annotate ]] || { echo "usage: $0 [--annotate]" >&2 && exit 2; }
for tool in hyprctl foot wtype grim jq ${annotate:+satty}; do
	command -v "$tool" >/dev/null || { echo "$tool is missing" >&2 && exit 1; }
done

class=nvsql-demo
cells=132x36
images=docs/images
started=$(mktemp -u)
window=

close() {
	[[ -z $window ]] || kill "$window" 2>/dev/null || true
	rm -f "$started"
}
trap close EXIT

fail() { echo "$*" >&2 && exit 1; }

# where prints the place of the window as grim wants it, or nothing.
where() {
	hyprctl -j clients | jq -r --arg class "$class" \
		'first(.[] | select(.class == $class)) | "\(.at[0]),\(.at[1]) \(.size[0])x\(.size[1])"'
}

# Nothing of the desktop belongs in a picture: no round corners, border or shadow. The
# rule is for our window only, and Hyprland forgets it when it reads its config again.
rule="hl.window_rule({
	name = '$class', match = { class = '^$class\$' },
	float = true, center = true, rounding = 0, border_size = 0, no_shadow = true, no_anim = true,
})"

# press gives its arguments to wtype, but only if they end up in our window.
press() {
	[[ $(hyprctl -j activewindow | jq -r '.class // ""') == "$class" ]] || fail "Another window has the focus, so I stopped typing."
	wtype "$@"
	sleep 0.3
}
pane() { press -M ctrl w -m ctrl && press "$1"; }
enter() { press -k Return; }

shoot() {
	sleep 1
	grim -g "$(where)" "$images/$1.png"
	echo "$images/$1.png"
}

open_demo() {
	rm -f "$started"
	NVSQL_DEMO_STARTED=$started foot --app-id="$class" --window-size-chars="$cells" --override=pad=0x0 scripts/demo.sh "$1" &
	window=$!
	for ((i = 0; i < 300; i++)); do
		[[ ! -e $started ]] || break
		kill -0 "$window" 2>/dev/null || break
		sleep 0.2
	done
	[[ -e $started ]] || fail "The demo didn't start. To see why: just demo $1"
	[[ $(hyprctl -j clients | jq --arg class "$class" 'any(.[]; .class == $class and .floating)') == true ]] ||
		fail "The window doesn't float, so its rule didn't work. Hyprland said: $answer"
	sleep 2
}

mkdir -p "$images"
answer=$(hyprctl eval "$rule" 2>&1) || true
for theme in light dark; do
	open_demo "$theme"
	enter # connect
	sleep 1
	enter # there is no password
	sleep 2

	pane l
	press gg3j
	enter
	sleep 1
	pane h
	press jjj
	enter
	shoot "main-$theme"

	pane l
	press ggjgK
	shoot "plan-$theme"

	kill "$window"
	wait "$window" 2>/dev/null || true
	window=
done

[[ -n $annotate ]] || exit 0
for picture in "$images"/{main,plan}-{light,dark}.png; do
	satty --filename "$picture" --output-filename "$picture" --early-exit
done
