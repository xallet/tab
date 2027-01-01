//go:build !windows

package main

import "github.com/ebitengine/purego"

// openLibrary shares the library's symbols by name, so that one opened after it finds it.
func openLibrary(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

func findSymbol(library uintptr, name string) (uintptr, error) { return purego.Dlsym(library, name) }
