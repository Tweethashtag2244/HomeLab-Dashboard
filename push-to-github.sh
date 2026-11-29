#!/usr/bin/env bash
set -euo pipefail

# Helper script to create the GitHub repository 'HomeLab-Dashboard' (Private by default)
# and push all three branches (main, admin-panel, public-panel).
#
# Usage:
#   ./push-to-github.sh            # Creates a private repo via gh CLI and pushes all branches
#   VISIBILITY=public ./push-to-github.sh

REPO_NAME="${REPO_NAME:-HomeLab-Dashboard}"
VISIBILITY="${VISIBILITY:-private}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if ! command -v gh >/dev/null 2>&1; then
  echo "Error: GitHub CLI ('gh') is not installed."
  echo "Install gh (https://cli.github.com/) and run 'gh auth login', or manually add a remote:"
  echo "  git remote add origin git@github.com:<YOUR_USER>/$REPO_NAME.git"
  echo "  git push -u origin main admin-panel public-panel"
  exit 1
fi

if ! gh auth status >/dev/null 2>&1; then
  echo "GitHub CLI is not authenticated. Run 'gh auth login' first, then re-run this script."
  exit 1
fi

if git remote get-url origin >/dev/null 2>&1; then
  echo "Remote 'origin' already set: $(git remote get-url origin)"
  git push -u origin main admin-panel public-panel
else
  gh repo create "$REPO_NAME" "--$VISIBILITY" --source=. --remote=origin
  git push -u origin main admin-panel public-panel
fi
