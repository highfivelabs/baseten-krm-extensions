// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// The baseten-krm-extensions manager: one generic controller per generated kind.
// --groups limits it to some API groups.
package main

import (
	extensions "github.com/highfivelabs/baseten-krm-extensions"
	"github.com/highfivelabs/krm-rest-runtime/manager"
)

func main() {
	manager.Main(manager.Options{Vendor: extensions.Vendor, Types: extensions.Types, Hooks: extensions.Hooks})
}
