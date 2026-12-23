#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
# Regenerate types.yaml, config/crds and zz_generated.report.md from the
# pinned specs. RUNTIME is a krm-rest-runtime checkout (default: ../krm-rest-runtime).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd) root=$(cd "$here/../.." && pwd)
"$here/fetch-specs.sh"
runtime=${RUNTIME:-$root/../krm-rest-runtime}
# Kinds for API resources Terraform has no type for (vendor.yaml's apiKinds)
# are a patch on a copy of the pinned generator until it has them itself.
generator=$(mktemp -d)
trap 'rm -rf "$generator"' EXIT
cp "$runtime"/gen/*.py "$generator/"
patch -s -f -F 0 -d "$generator" -p1 < "$here/api-kinds.patch"
python3 "$generator/krmgen.py" "$here/vendor.yaml" "$root"
python3 "$runtime/gen/examples.py" "$root"
python3 "$here/rbac.py" "$root"
