#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
module_dir=$(go list -m -f '{{.Dir}}' go.laravel.com)
printf '%s/docs\n' "$module_dir"
