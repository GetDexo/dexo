package main

import "testing"

func TestBatchFilename(t *testing.T) {
	tests := []struct{ url, want string }{
		{"https://example.com/a.zip?token=private", "0001-a.zip"},
		{"https://example.com/", "0001-download"},
		{"https://example.com/a%3Ab.txt", "0001-a_b.txt"},
	}
	for _, tc := range tests {
		if got := batchFilename(1, tc.url); got != tc.want {
			t.Errorf("batchFilename(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}
