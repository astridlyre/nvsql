#!/usr/bin/env bash
# Takes the pictures of the README and the docs into docs/images. It opens the demo in
# a window of its own and types into it, so leave the keyboard alone for the minute or
# two this takes: it stops if another window gets the focus.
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

# The theme and the size of a window, and the scenes to play in it.
windows=(
	"dark 132x36 main plan"
	"light 132x36 main"
	"dark 124x28 menu mistake relations row filter exporting"
)

class=nvsql-demo
images=docs/images
work=$(mktemp -d)
started=$work/started
window=

close() {
	[[ -z $window ]] || kill "$window" 2>/dev/null || true
	rm -rf "$work"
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
control() { press -M ctrl "$1" -m ctrl; }
pane() { control w && press "$1"; }
enter() { press -k Return; }
escape() { press -k Escape; }

# These lead to a pane from any other.
sidebar() { pane h; }
query() { pane h && pane l && pane k; }
results() { query && pane j; }

# write puts a statement below the others, at the speed of a quick typist: that is when
# the menu opens. forget takes it away again.
write() { press G && press o && enter && press -d 40 "$1"; }
forget() { escape && press u; }

# shoot takes the picture of a scene.
shoot() {
	sleep 1
	grim -g "$(where)" "$images/$1.png"
	pictures+=("$images/$1.png")
	echo "$images/$1.png"
}

# A scene may begin in any pane. It shoots its picture, and then leaves things as they
# were, apart from the last result.

main() {
	query
	press gg3j # the revenue of each author
	enter
	sleep 1
	sidebar
	press gg
	press /orders
	enter
	enter # opens its columns
	shoot "main-$1"
}

plan() {
	query
	press ggj
	press gK
	shoot "plan-$1"
	results
	escape
}

menu() {
	query
	write "select c.name, o.status from customers c join orders o on "
	shoot menu
	forget
}

mistake() {
	query
	press G
	enter
	shoot mistake
}

relations() {
	sidebar
	press gg
	press /books
	enter
	press I
	shoot relations
	escape
}

row() {
	sidebar
	press gg
	press /customers
	enter
	press p
	sleep 1
	results
	enter
	shoot row
	escape
	escape
}

filter() {
	query
	press gs
	sleep 1
	press f
	press cust
	shoot filter
	escape
	escape
}

# The export is of millions of rows, so that there is time for a picture on the way.
# ctrl+c leaves no file.
exporting() {
	query
	write "select a.id, a.name, b.name as other from customers a cross join customers b;"
	escape
	enter
	sleep 5 # until the rows are counted
	results
	press ej
	press "$work/pairs"
	enter
	sleep 3
	shoot exporting
	control c
	query
	forget
}

open_demo() {
	rm -f "$started"
	NVSQL_DEMO_STARTED=$started foot --app-id="$class" --window-size-chars="$2" --override=pad=0x0 scripts/demo.sh "$1" &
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
pictures=()
for line in "${windows[@]}"; do
	read -r theme cells scenes <<<"$line"
	open_demo "$theme" "$cells"
	enter # connect
	sleep 1
	enter # there is no password
	sleep 2
	for scene in $scenes; do
		"$scene" "$theme"
	done
	kill "$window"
	wait "$window" 2>/dev/null || true
	window=
done

[[ -n $annotate ]] || exit 0
for picture in "${pictures[@]}"; do
	satty --filename "$picture" --output-filename "$picture" --early-exit
done
