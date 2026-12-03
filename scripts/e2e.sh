#!/usr/bin/env bash
# End-to-end exit test for the M1 thin loop (charter §14.6).
# Usage: scripts/e2e.sh [path/to/kilnmark]   (default: bin/kilnmark)
set -euo pipefail

KM="$(realpath "${1:-bin/kilnmark}")"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null

pass() { printf '  \033[32mPASS\033[0m %s\n' "$*"; }
die()  { printf '  \033[31mFAIL\033[0m %s\n' "$*"; exit 1; }
expect_ok()   { local d="$1"; shift; "$@" >/dev/null 2>"$WORK/err" && pass "$d" || { cat "$WORK/err"; die "$d"; }; }
expect_fail() { local d="$1"; shift; if "$@" >/dev/null 2>"$WORK/err"; then die "$d (unexpectedly succeeded)"; else pass "$d"; fi; }

ssh-keygen -q -t ed25519 -N '' -C alice -f "$WORK/alice"
ssh-keygen -q -t ed25519 -N '' -C mallory -f "$WORK/mallory"

setup_identity() {
  git -C "$1" config user.name Alice
  git -C "$1" config user.email alice@example.com
  git -C "$1" config user.signingkey "$WORK/alice"
}

echo "== setup"
git init -q --bare -b main "$WORK/remote.git"
git init -q -b main "$WORK/a"
setup_identity "$WORK/a"
cd "$WORK/a"
cat > kilnmark.yaml <<'EOF'
version: 1
checks:
  test:
    executor: host
    run: [sh, -c, "test -f hello.txt && grep -q world hello.txt"]
EOF
"$KM" init >/dev/null 2>&1
git add -A && git commit -q -m "add kilnmark"
git remote add origin "$WORK/remote.git"

echo "== 1. prove a dirty working tree"
echo "hello world" > hello.txt
expect_ok "prove on dirty tree" "$KM" prove test
expect_ok "verify working tree" "$KM" verify test

note_lines() { git notes --ref=kilnmark show "$("$KM" verify --json test 2>/dev/null | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["tree"])')" | grep -c .; }
"$KM" prove test 2>&1 | grep -q "already proven" && pass "re-prove of a proven tree is skipped" || die "re-prove was not skipped"
expect_ok "prove --force re-runs" "$KM" prove --force test
[ "$(note_lines)" = 1 ] && pass "re-proving replaces the old proof (note has 1 line)" || die "note has $(note_lines) lines, want 1"

echo "== 2. commit, push code and notes"
git add hello.txt && git commit -q -m "hello"
expect_ok "proof applies to the commit (same tree)" "$KM" verify --rev HEAD test
git push -q origin main
expect_ok "sync proofs" "$KM" sync

echo "== 3. fresh clone, same tree via a different commit"
git clone -q "$WORK/remote.git" "$WORK/b"
setup_identity "$WORK/b"
cd "$WORK/b"
expect_ok "fetch proofs" "$KM" sync --no-push
SQUASHED="$(git commit-tree 'HEAD^{tree}' -m 'squashed elsewhere')"
[ "$SQUASHED" != "$(git rev-parse HEAD)" ] || die "expected a distinct commit"
expect_ok "verify a different commit with the same tree" "$KM" verify --rev "$SQUASHED" --trust-ref HEAD test

echo "== 4. failure cases"
TREE="$(git rev-parse 'HEAD^{tree}')"
git notes --ref=kilnmark show "$TREE" > "$WORK/note.orig"
python3 -I - "$WORK/note.orig" > "$WORK/note.bad" <<'EOF'
import base64, json, sys
env = json.loads(open(sys.argv[1]).readline())
st = json.loads(base64.b64decode(env["payload"]))
st["predicate"]["logDigest"] = "sha256:" + "0" * 64
env["payload"] = base64.b64encode(json.dumps(st).encode()).decode()
print(json.dumps(env))
EOF
git notes --ref=kilnmark add -f -F "$WORK/note.bad" "$TREE"
expect_fail "tampered proof is rejected" "$KM" verify --rev HEAD test
git notes --ref=kilnmark add -f -F "$WORK/note.orig" "$TREE"
expect_ok "restored proof verifies" "$KM" verify --rev HEAD test

echo "mallory@example.com namespaces=\"kilnmark\" $(cut -d' ' -f1,2 "$WORK/mallory.pub")" > "$WORK/mallory_signers"
expect_fail "unknown signer is rejected" "$KM" verify --rev HEAD --allowed-signers "$WORK/mallory_signers" test

echo "changed" >> hello.txt
expect_fail "changed file has no proof" "$KM" verify test
git checkout -q hello.txt

expect_fail "host proof fails --min-trust medium" "$KM" verify --rev HEAD --min-trust medium test

echo "== 5. pre-push hook"
cd "$WORK/a"
expect_ok "install hook" "$KM" hook install
echo "hello world, again" > hello.txt
git commit -q -am "unproven change"
expect_fail "push of unproven commit is blocked" env KILNMARK="$KM" git push -q origin main
expect_ok "prove it" "$KM" prove --rev HEAD test
expect_ok "push now succeeds" env KILNMARK="$KM" git push -q origin main

echo "== all exit-test checks passed"
