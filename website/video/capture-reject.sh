#!/usr/bin/env bash
# Runs the Reject beat of the launch video for real, and keeps what it
# printed and what the control UI showed.
#
# It builds writ from a Git ref (default HEAD), then runs `writ serve --dev`
# three times over one data directory: as alice, who adds the quick start's
# stack and plans it; as bob, who rejects the plan; and as alice again,
# whose apply Writ refuses. `writ serve --dev` names its one user after the
# operating system's, so each run is inside a bubblewrap sandbox whose
# /etc/passwd calls this uid alice or bob. The sandbox has its own root
# directory, which this uid owns, because writ serve refuses a scratch
# directory under one that another uid owns. Nothing is edited afterwards.
#
# It writes shots/reject.txt, the transcript index.html copies, and
# shots/plan-rejected.webp, the plan's page once bob has rejected it. It
# listens only on loopback. The plan downloads hashicorp/random 3.9.1 through
# registry.opentofu.org, as the quick start does. PROVIDERS names a
# directory that already holds the provider, as a plugin cache does
# (registry.opentofu.org/hashicorp/random/3.9.1/linux_amd64/), to use that
# copy and download nothing.
#
#   nix shell nixpkgs#bun nixpkgs#chromium nixpkgs#libwebp nixpkgs#bubblewrap -c ./capture-reject.sh v0.1.12
#
# OpenTofu comes from the flake's nixpkgs. REASON sets the reason bob gives.

set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
ref=${1:-HEAD}
reason=${REASON:-needs three words, not two}
listen=127.0.0.1:${PORT:-7391}
work=$(mktemp -d "${TMPDIR:-/var/tmp}/writ-video-reject-XXXXXX")
writ=$work/writ

stop() {
  pkill -INT -f "^$writ serve" 2>/dev/null || true
  for _ in $(seq 50); do pgrep -f "^$writ serve" >/dev/null || break; sleep 0.1; done
}
trap 'stop; rm -rf "$work"' EXIT

mkdir -p "$work/src" "$work/home" "$work/data" "$work/png" "$here/shots"
git -C "$repo" archive "$ref" | tar -x -C "$work/src"
(cd "$work/src" && CGO_ENABLED=0 go build -o "$writ" ./cmd/writ)

for name in alice bob; do
  printf '%s:x:%s:%s::%s:/bin/sh\n' "$name" "$(id -u)" "$(id -g)" "$work/home" > "$work/passwd.$name"
  printf '[user]\n\tname = %s\n\temail = %s@example.com\n' "$name" "$name" > "$work/gitconfig.$name"
done

lock=(tofu providers lock)
config=()
if [[ -n ${PROVIDERS:-} ]]; then
  mkdir -p "$work/plugins/registry.opentofu.org/hashicorp"
  cp -r "$PROVIDERS/registry.opentofu.org/hashicorp/random" "$work/plugins/registry.opentofu.org/hashicorp/"
  rm -f "$work"/plugins/registry.opentofu.org/hashicorp/random/*/*/*.sum "$work"/plugins/registry.opentofu.org/hashicorp/random/*/*/*.verified
  lock+=("-fs-mirror=$work/plugins")
  mkdir "$work/scratch"
  printf 'tofu {\n  binary       = "%s"\n  plugin_cache = "%s"\n  scratch_dir  = "%s"\n}\n' "$(command -v tofu)" "$work/plugins" "$work/scratch" > "$work/dev.hcl"
  config=(--config "$work/dev.hcl")
fi

# as NAME COMMAND...: run a command as the person NAME.
as() {
  local name=$1 dir=$PWD
  shift
  [[ $dir == "$work"/* ]] || dir=$work/home
  bwrap --ro-bind /nix /nix --ro-bind /etc /etc --ro-bind /run /run --ro-bind /bin /bin --ro-bind /usr /usr \
    --dev /dev --proc /proc --tmpfs /tmp --bind "$work" "$work" --chdir "$dir" \
    --ro-bind "$work/passwd.$name" /etc/passwd \
    --setenv USER "$name" --setenv LOGNAME "$name" --setenv HOME "$work/home" \
    --setenv XDG_DATA_HOME "$work/data" --setenv XDG_CONFIG_HOME "$work/config-$name" \
    --setenv XDG_CACHE_HOME "$work/cache" --setenv GIT_CONFIG_GLOBAL "$work/gitconfig.$name" \
    --setenv PATH "$(dirname "$writ"):$PATH" --die-with-parent -- "$@"
}

serve() {
  stop
  as "$1" "$writ" serve --dev --listen "$listen" "${config[@]}" > "$work/serve-$1.log" 2>&1 &
  for _ in $(seq 100); do grep -q '^ready in' "$work/serve-$1.log" && return; sleep 0.1; done
  cat "$work/serve-$1.log" >&2
  exit 1
}

# say NAME COMMAND...: run a writ command as NAME, and keep it and what it printed.
say() {
  local name=$1
  shift
  local arg line="$name\$"
  for arg in "$@"; do
    [[ $arg == *' '* ]] && arg="\"$arg\""
    line+=" $arg"
  done
  echo "$line" >> "$work/reject.txt"
  (cd "$work/home/writ-demo/app" && as "$name" "$@") >> "$work/reject.txt" 2>&1 || true
}

# The stack of docs/get-started/quick-start.md.
mkdir -p "$work/home/writ-demo/app"
cat > "$work/home/writ-demo/app/main.tf" <<'EOF'
terraform {
  backend "http" {}

  required_providers {
    random = { source = "hashicorp/random", version = "3.9.1" }
  }
}

resource "random_pet" "name" {
  length = 2
}

output "name" {
  value = random_pet.name.id
}
EOF
(
  cd "$work/home/writ-demo"
  as alice git init -q -b main
  (cd app && as alice "${lock[@]}" > /dev/null)
  as alice git add .
  as alice git commit -q -m "one stack"
)

serve alice
(cd "$work/home/writ-demo" && as alice writ repo add . > /dev/null)
say alice writ plan --remote
id=$(grep -o -m1 'Plan [0-9a-f]\{32\}' "$work/reject.txt" | cut -d' ' -f2) || true
if [[ -z $id ]]; then
  cat "$work/reject.txt" "$work/serve-alice.log" >&2
  exit 1
fi

serve bob
login=$(grep -o -m1 'http://[^ ]*/ui/login/dev?code=[A-Z0-9-]*' "$work/serve-bob.log")
base=${login%%/ui/*}
say bob writ reject --remote "$id" --reason "$reason"
cat > "$work/shots.json" <<EOF
[{ "url": "$login", "width": 1280, "height": 720 },
 { "url": "$base/ui/plans/$id", "out": "$work/png/plan-rejected.png", "width": 1280, "height": 720, "dpr": 2, "full": true, "maxHeight": 1700 }]
EOF
bun "$here/../scripts/shoot.ts" "$work/shots.json" > /dev/null

serve alice
say alice writ apply --remote "$id"
stop

cp "$work/reject.txt" "$here/shots/reject.txt"
cwebp -quiet -q 90 -m 6 "$work/png/plan-rejected.png" -o "$here/shots/plan-rejected.webp"
cat "$here/shots/reject.txt"
