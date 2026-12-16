//go:build !darwin && !windows

package secretref

// Linux remains unavailable until a direct Secret Service backend is verified.
func systemDriver() credentialDriver { return nil }
