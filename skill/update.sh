#!/usr/bin/env bash
#
# update.sh — upgrade this skill (binary + skill files) to the latest
# GitHub release. Portable self-update pattern shared with ask-gemini-skill;
# to reuse in another skill, copy this file and change the REPO /
# SKILL_NAME / BIN vars below. The repo must ship a Makefile whose
# `install` target accepts a SKILL_DIR override.
#
# What it does:
#   1. Resolves its own directory as the skill install location — so it
#      upgrades wherever it was installed (~/.claude or a project-level
#      .claude).
#   2. Reads the latest release tag from the GitHub API.
#   3. Without --yes, prints the plan and exits (so the caller can confirm).
#      With --yes (or an interactive yes), clones the tag into the system
#      temp dir, runs `make install SKILL_DIR=<here>`, then removes the
#      checkout.
#
# No files are written outside the system temp dir; the checkout is removed
# on exit. Requires git, curl, and the Go toolchain.
#
# Usage:
#   update.sh            # show the plan (current → latest), confirm if a TTY
#   update.sh --yes      # apply without prompting (the agent-driven path)

set -euo pipefail

# --- Portable configuration: edit these three to reuse in another skill -------
REPO="akostibas/voice-mode-skill"
SKILL_NAME="voice-mode"
BIN="voice-mode"            # binary that reports --version
# -----------------------------------------------------------------------------

API_URL="https://api.github.com/repos/${REPO}/releases/latest"
CLONE_URL="https://github.com/${REPO}.git"

die() { echo "${SKILL_NAME} update: $*" >&2; exit 1; }

need() { command -v "$1" >/dev/null 2>&1 || die "$1 not found — $2"; }
need curl "install curl and retry"
need git "install git and retry"
need go "install the Go toolchain (https://go.dev/dl) and retry"

assume_yes=false
[[ "${1:-}" == "--yes" || "${1:-}" == "-y" ]] && assume_yes=true

SKILL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

current=""
if [[ -n "$BIN" ]] && command -v "$BIN" >/dev/null 2>&1; then
  current="$("$BIN" --version 2>/dev/null || true)"
fi

release_json="$(curl -fsSL -H "Accept: application/vnd.github+json" "$API_URL" 2>/dev/null)" \
  || die "could not reach GitHub (offline or rate-limited)"
if command -v jq >/dev/null 2>&1; then
  latest="$(printf '%s' "$release_json" | jq -r '.tag_name // empty')"
else
  latest="$(printf '%s' "$release_json" | grep -o '"tag_name"[[:space:]]*:[[:space:]]*"[^"]*"' | head -1 | sed 's/.*"\([^"]*\)"$/\1/')"
fi
[[ -n "$latest" ]] || die "could not determine the latest release tag"

echo "Skill dir: $SKILL_DIR"
echo "Current:   ${current:-unknown}"
echo "Latest:    $latest"

if [[ -n "$current" && "$current" == "$latest" ]]; then
  echo "Already up to date."
  exit 0
fi

if ! $assume_yes; then
  if [[ -t 0 ]]; then
    read -r -p "Upgrade ${SKILL_NAME} to ${latest}? [y/N] " reply
    [[ "$reply" =~ ^[Yy]$ ]] || { echo "Aborted."; exit 0; }
  else
    echo
    echo "Re-run with --yes to upgrade (reinstalls the binary and skill to the locations above)."
    exit 0
  fi
fi

tmp="$(mktemp -d "${TMPDIR:-/tmp}/${SKILL_NAME}-update.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

echo "Cloning ${latest} into a temp checkout..."
git clone --quiet --depth 1 --branch "$latest" "$CLONE_URL" "$tmp" \
  || die "git clone of $latest failed"

echo "Installing (make install SKILL_DIR=$SKILL_DIR)..."
make -C "$tmp" install SKILL_DIR="$SKILL_DIR" \
  || die "make install failed"

echo "Upgraded ${SKILL_NAME} ${current:-?} → ${latest}."
