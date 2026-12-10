package checker

import (
	"fmt"
	"os"
	"path/filepath"
)

// ensureGlobalLoaded checks if a global symbol needs to be lazy loaded and loads it
func (tc *TypeChecker) ensureGlobalLoaded(name string) {
	if libFile, ok := tc.lazyLibMap[name]; ok {
		if tc.typescriptLibPath != "" {
			fullPath := filepath.Join(tc.typescriptLibPath, libFile)
			if tc.loadedLibFiles[fullPath] || tc.loadedLibFiles[canonicalLibPath(fullPath)] {
				return
			}
		}

		if debugLibLoadingEnabled {
			fmt.Fprintf(os.Stderr, "Lazy loading lib for symbol '%s': %s\n", name, libFile)
		}
		tc.loadRealTypeScriptLibs([]string{libFile})
	}
}
