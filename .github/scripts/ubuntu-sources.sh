#!/usr/bin/env bash
set -euo pipefail

# These ephemeral GitHub runners need only Ubuntu packages. Exclude unrelated
# vendor feeds from apt refreshes, including the one Playwright runs via sudo.
sources=/etc/apt/sources.list.d/ubuntu.sources
if [[ ! -s "$sources" ]]; then
  sources=/etc/apt/sources.list
fi
test -s "$sources"
printf 'Dir::Etc::sourcelist "%s";\nDir::Etc::sourceparts "-";\n' "$sources" |
  sudo tee /etc/apt/apt.conf.d/99pagedrill-ubuntu >/dev/null
