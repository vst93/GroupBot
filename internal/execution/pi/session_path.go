package pi

import "path/filepath"

// sameSessionFile accepts the clean path or a symlink-resolved representation
// reported by the native CLI. The caller still validates the session header ID;
// this helper only compares the persisted file location.
func sameSessionFile(expected, actual string) bool {
	if expected == "" || actual == "" || !filepath.IsAbs(expected) || !filepath.IsAbs(actual) {
		return false
	}
	cleanExpected, cleanActual := filepath.Clean(expected), filepath.Clean(actual)
	if cleanExpected == cleanActual {
		return true
	}
	resolvedExpected, errExpected := filepath.EvalSymlinks(cleanExpected)
	resolvedActual, errActual := filepath.EvalSymlinks(cleanActual)
	return errExpected == nil && errActual == nil && filepath.Clean(resolvedExpected) == filepath.Clean(resolvedActual)
}

func validSessionState(expectedFile, actualFile, expectedID, actualID string, create bool) bool {
	if actualID == "" || !sameSessionFile(expectedFile, actualFile) {
		return false
	}
	return create || expectedID == "" || actualID == expectedID
}
