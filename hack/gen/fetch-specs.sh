#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
# Download the vendor's OpenAPI specs at the commits vendor.yaml pins.
# Baseten's management API spec, served live at https://api.baseten.co/v1/spec,
# is committed in basetenlabs/baseten-go; this is that file at a pinned commit
# (identical to the live one on 2026-12-04).
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p specs
[ -s specs/baseten.json ] || curl -fsSL -o specs/baseten.json "https://raw.githubusercontent.com/basetenlabs/baseten-go/bf29b40a36daef871c47528b86b9892c09c8be24/internal/tools/apigen/specs/management.json"
