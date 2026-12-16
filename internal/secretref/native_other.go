//go:build !windows

package secretref

// macOS and Linux are deliberately unavailable until direct, Go 1.23
// compatible native backends can be verified without external processes.
func systemDriver() credentialDriver { return nil }
