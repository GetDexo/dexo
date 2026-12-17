package manager

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// BenchmarkThreeThousandJobListAPI measures the authenticated response consumed
// by the desktop UI, including the manager snapshot, sorting, and JSON output.
func BenchmarkThreeThousandJobListAPI(b *testing.B) {
	m, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	base := time.Now().UTC()
	for i := 0; i < 3000; i++ {
		id := fmt.Sprintf("%012x", i+1)
		created := base.Add(time.Duration(i) * time.Microsecond)
		m.jobs[id] = &Job{ID: id, Type: "file", URL: fmt.Sprintf("https://example.com/file-%d", i),
			Output: fmt.Sprintf("/downloads/file-%d", i), Parts: 1, State: Completed,
			CreatedAt: created, UpdatedAt: created}
	}
	const token = "queue-scale-benchmark-token"
	handler := Handler(m, token)
	request := httptest.NewRequest(http.MethodGet, "/v1/jobs?all=true", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	var bytes int
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			b.Fatalf("list returned %d: %s", response.Code, response.Body.String())
		}
		bytes = response.Body.Len()
	}
	b.ReportMetric(float64(bytes), "bytes/response")
}
