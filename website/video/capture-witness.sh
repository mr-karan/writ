#!/usr/bin/env bash
# Builds the archived source with one dev-only approval rule, so the binary
# it runs is not a release build: writ serve --dev takes no approval rules,
# and the video needs a real refusal of an author's own approval. Fails if
# the DevConfig policy anchor is missing. No source in the checkout is patched.
# All runtime traffic stays inside a fresh loopback network namespace.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
ref=${1:-HEAD}
export TMPDIR=${TMPDIR:-/var/tmp/writ-video}
mkdir -p "$TMPDIR"

listen=127.0.0.1:${PORT:-7391}
# window.rego refuses prod applies from 09:00 to 16:00 Asia/Kolkata on
# weekdays, which would stop the run before its apply.
if [[ $(TZ=Asia/Kolkata date +%u) -le 5 ]] && ((10#$(TZ=Asia/Kolkata date +%H) >= 9 && 10#$(TZ=Asia/Kolkata date +%H) < 16)); then
  echo "run outside 09:00 to 16:00 Asia/Kolkata on weekdays: the example window rule denies the apply" >&2
  exit 1
fi
if [[ ${1:-} != --offline ]]; then
  work=$(mktemp -d "$TMPDIR/writ-video-witness-XXXXXX")
  writ=$work/writ
  trap 'rm -rf "$work"' EXIT
  mkdir -p "$work/src" "$work/home" "$work/data" "$work/png" "$here/shots"
  git -C "$repo" archive "$ref" | tar -x -C "$work/src"
  anchor='Policy: authz.Policy{'
  test "$(grep -Fc "$anchor" "$work/src/internal/server/dev.go")" = 1 || { echo "DevConfig policy anchor missing or ambiguous" >&2; exit 1; }
  sed -i '/Policy: authz.Policy{/a\            Approvals: []authz.ApprovalRule{{Stacks: []string{"**"}, Envs: []string{"*"}, Risks: authz.Risks, Need: 1}},' "$work/src/internal/server/dev.go"
  : "${PROVIDERS:?set PROVIDERS to the local OpenTofu provider cache}"
  (cd "$work/src" && unshare -rn env GOPROXY=off CGO_ENABLED=0 go build -o "$writ" ./cmd/writ)

  unshare -rn bash -c 'ip link set lo up; exec "$@"' _ "$0" --offline "$work"
  exit
fi
work=$2
writ=$work/writ
stop() {
  pkill -INT -f "^$writ serve" 2>/dev/null || true
  for _ in $(seq 50); do pgrep -f "^$writ serve" >/dev/null || break; sleep 0.1; done
}
finish() {
  local status=$?
  stop
  if ((status)); then
    tail -12 "$work/witness.txt" >&2 || true
  fi
}
trap finish EXIT
printf '#!/bin/sh\nexec "%s" --no-sandbox "$@"\n' "$(command -v chromium)" > "$work/chromium"
chmod +x "$work/chromium"
export CHROMIUM=$work/chromium
for name in alice bob; do
  printf '%s:x:%s:%s::%s:/bin/sh\n' "$name" "$(id -u)" "$(id -g)" "$work/home" > "$work/passwd.$name"
  printf '[user]\n\tname = %s\n\temail = %s@example.com\n' "$name" "$name" > "$work/gitconfig.$name"
done

mkdir -p "$work/plugins" "$work/scratch"
printf 'tofu {\n  binary = "%s"\n  plugin_cache = "%s"\n  scratch_dir = "%s"\n}\n' "$(command -v tofu)" "$work/plugins" "$work/scratch" > "$work/dev.hcl"
for provider in tls/4.4.2 local/2.9.1; do
  provider=registry.opentofu.org/hashicorp/$provider/linux_amd64
  mkdir -p "$work/plugins/$provider"
  cp -L "$PROVIDERS/$provider/"* "$work/plugins/$provider/"
  rm -f "$work/plugins/$provider/"*.sum "$work/plugins/$provider/"*.verified
done
config=(--config "$work/dev.hcl")

mkdir -p "$work/policy"
# Every example rule, so the Policies page lists the whole set.
find "$work/src/examples/policy" -name '*.rego' ! -name '*_test.rego' -exec cp {} "$work/policy/" \;
printf 'policy {\n  set "examples" {\n    dir = "%s"\n    level = "mandatory"\n  }\n}\n' "$work/policy" >> "$work/dev.hcl"

# as NAME COMMAND...: run a command as the person NAME.
as() {
  local name=$1 dir=$PWD
  shift
  [[ $dir == "$work"/* ]] || dir=$work/home
  bwrap --ro-bind /nix /nix --ro-bind /etc /etc --ro-bind /run /run --ro-bind /bin /bin --ro-bind /usr /usr \
    --dev /dev --proc /proc --tmpfs /tmp --bind "$work" "$work" --chdir "$dir" \
    --ro-bind "$work/passwd.$name" /etc/passwd \
    --setenv TMPDIR /tmp --setenv TF_VAR_token not-a-real-token --setenv WRIT_ENV prod --setenv USER "$name" --setenv LOGNAME "$name" --setenv HOME "$work/home" \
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
  echo "$line" >> "$work/witness.txt"
  (cd "$work/home/writ-demo/app" && as "$name" "$@") >> "$work/witness.txt" 2>&1
}


mkdir -p "$work/home/writ-demo/app"
cat > "$work/home/writ-demo/app/main.tf" <<'EOF'
terraform {
  backend "http" {}
  required_providers {
    tls = { source = "hashicorp/tls", version = "4.4.2" }
    local = { source = "hashicorp/local", version = "2.9.1" }
  }
}
resource "tls_private_key" "key" {
  algorithm = "RSA"
  rsa_bits = 2048
}
resource "terraform_data" "name" {
  input = "writ-demo"
}
variable "token" {
  type = string
  sensitive = true
}
resource "terraform_data" "secret" {
  input = var.token
}
output "name" {
  value = terraform_data.name.output
}
EOF
(
  cd "$work/home/writ-demo"
  as alice git init -q -b main
  (cd app && as alice tofu providers lock -fs-mirror="$work/plugins" > /dev/null)
  as alice git add .
  as alice git commit -q -m "one stack"
)

serve alice
(cd "$work/home/writ-demo" && as alice writ repo add . > /dev/null)
refuse() {
  if say "$@"; then echo "expected refusal: $*" >&2; exit 1; else test "$?" = 1; fi
}
refuse alice writ plan --remote
grep -F 'Policy: denied' "$work/witness.txt"
grep -E 'deny: \[examples\] tls_private_key.key' "$work/witness.txt"
tf=$work/home/writ-demo/app/main.tf
sed -i 's/rsa_bits = 2048/rsa_bits = 4096/' "$tf"
say alice git commit -q -am "use a 4096-bit key"
say alice writ plan --remote
last_plan() { sed -nE 's/^Plan ([0-9a-f]{32}) .*/\1/p' "$work/witness.txt" | tail -1; }
older=$(last_plan)
test -n "$older"
serve bob
say bob writ approve --remote "$older"
serve alice
sed -i 's/input = "writ-demo"/input = "writ-demo-2"/' "$tf"
say alice git commit -q -am rename
say alice writ plan --remote
id=$(last_plan)
test -n "$id" && test "$older" != "$id"
refuse alice writ apply --remote "$older"
grep -E 'is (stale|superseded)' "$work/witness.txt"
refuse alice writ approve --remote "$id"

shoot() {
  local name=$1 route=$2 login base
  login=$(grep -o -m1 'http://[^ ]*/ui/login/dev?code=[A-Z0-9-]*' "$work/serve-alice.log")
  base=${login%%/ui/*}
  cat > "$work/pages.json" <<EOF
[{"url":"$login","width":1280,"height":720},
 {"url":"$base$route","out":"$work/png/$name.png","width":1280,"height":720,"dpr":2,"full":true,"eval":"document.body.innerText"}]
EOF
  bun "$here/../scripts/shoot.ts" "$work/pages.json" > "$work/$name.json"
  if [[ $name == witness-policies ]]; then
    bun -e 'const {value}=await Bun.file(process.argv[1]).json(); if (!/Require 4096-bit RSA keys/.test(value) || !/Block resource deletions in prod/.test(value)) throw Error(value)' "$work/$name.json"
  else
    bun -e 'const {value}=await Bun.file(process.argv[1]).json(); if (!value.includes(process.argv[2])) throw Error("plan ID absent from page text")' "$work/$name.json" "$id"
  fi
  if grep -Fq "Sign in" "$work/$name.json"; then echo "session expired before $name" >&2; exit 1; fi
  if grep -Fq not-a-real-token "$work/$name.json"; then exit 1; fi
  cwebp -quiet -q 94 "$work/png/$name.png" -o "$work/$name.webp"
}
shoot witness-plan-pending "/ui/plans/$id"
grep -Fq '(sensitive)' "$work/witness-plan-pending.json"
grep -Fiq 'passed' "$work/witness-plan-pending.json"
serve bob
say bob writ approve --remote "$id"
serve alice
say alice writ apply --remote "$id"
say alice writ audit --remote --plan "$id" --changes
shoot witness-plan-applied "/ui/plans/$id"
# One more commit that breaks three rules: it deletes a resource in prod,
# replaces the protected key, and writes a world-readable file.
python3 - "$tf" <<'EDIT'
import sys
path = sys.argv[1]
s = open(path).read()
s = s.replace('rsa_bits = 4096', 'rsa_bits = 8192')
s = s.replace('resource "terraform_data" "name" {\n  input = "writ-demo-2"\n}\n', '')
s = s.replace('output "name" {\n  value = terraform_data.name.output\n}\n', '')
s += 'resource "local_file" "note" {\n  filename = "note.txt"\n  content = "hello"\n  file_permission = "0777"\n}\n'
open(path, "w").write(s)
EDIT
say alice git commit -q -am "tidy up"
refuse alice writ plan --remote
for needle in 'deny: [examples] terraform_data.name: a plan deletes nothing in prod' 'deny: [examples] tls_private_key.key: a tls_private_key is never replaced' 'warn: [examples] local_file.note: file_permission is 0777'; do
  grep -F "$needle" "$work/witness.txt"
done
serve alice
shoot witness-audit "/ui/audit?plan=$id"
serve alice
shoot witness-policies "/ui/policies"
(cd "$work/home/writ-demo/app" && as alice python3 - <<'MCP'
import json, subprocess
p = subprocess.Popen(["writ", "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
def send(message):
    p.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
    p.stdin.flush()
send({"id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"writ-demo","version":"1"}}})
assert "result" in json.loads(p.stdout.readline())
send({"method":"notifications/initialized"})
send({"id":2,"method":"tools/list","params":{}})
names = [tool["name"] for tool in json.loads(p.stdout.readline())["result"]["tools"]]
assert "plan" in names and not {"approve","apply"}.intersection(names)
print(*names, sep="\n")
p.stdin.close()
assert p.wait(timeout=10) == 0
MCP
) > "$work/witness-mcp.txt"
for needle in 'cannot approve it' 'Approved plan' 'applied at'; do grep -F "$needle" "$work/witness.txt"; done
if grep -Fq not-a-real-token "$work/witness.txt"; then exit 1; fi
cp "$work"/witness*.webp "$work"/witness*.txt "$here/shots/"
echo "Verified $id across the transcript and plan and audit pages, policy passed, (sensitive) visible, canary absent."
