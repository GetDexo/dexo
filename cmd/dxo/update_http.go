package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"

	"github.com/GetDexo/dexo/internal/updatecheck"
	"github.com/GetDexo/dexo/internal/updateprepare"
)

func updateCheckHandler(token, currentVersion string, check func(context.Context, string) (updatecheck.Result, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+address {
			http.Error(w, "cross-origin update request rejected", http.StatusForbidden)
			return
		}
		result, err := check(r.Context(), currentVersion)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
}

type updateInstallRequest struct {
	Version string `json:"version"`
}

type updateInstallResponse struct {
	Version    string `json:"version"`
	ResultPath string `json:"result_path"`
}

// updateInstallHandler starts only a verified, versioned public release. The
// helper waits for this service process to exit before touching the install.
func updateInstallHandler(
	token, currentVersion string,
	check func(context.Context, string) (updatecheck.Result, error),
	managed func() error,
	prepare func(context.Context, string, string, *http.Client) (updateprepare.Prepared, error),
	launch func(updateprepare.Prepared, string) (string, error),
	stop func(),
) http.Handler {
	var installing atomic.Bool
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+address {
			http.Error(w, "cross-origin update request rejected", http.StatusForbidden)
			return
		}
		if !installing.CompareAndSwap(false, true) {
			http.Error(w, "an update is already being installed", http.StatusConflict)
			return
		}
		started := false
		defer func() {
			if !started {
				installing.Store(false)
			}
		}()
		var request updateInstallRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || !updatecheck.ValidReleaseVersion(request.Version) {
			http.Error(w, "a valid release version is required", http.StatusBadRequest)
			return
		}
		var extra any
		if err := decoder.Decode(&extra); err == nil {
			http.Error(w, "only one request is accepted", http.StatusBadRequest)
			return
		} else if !errors.Is(err, io.EOF) {
			http.Error(w, "invalid request JSON", http.StatusBadRequest)
			return
		}
		latest, err := check(r.Context(), currentVersion)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if latest.Status != "update_available" || latest.LatestVersion != request.Version {
			http.Error(w, "the requested version is no longer the latest available update; check again", http.StatusConflict)
			return
		}
		if err := managed(); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		prepared, err := prepare(r.Context(), latest.LatestVersion, "", nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if err := r.Context().Err(); err != nil {
			http.Error(w, "update request was canceled", http.StatusRequestTimeout)
			return
		}
		resultPath, err := launch(prepared, "")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		started = true
		requestDone := r.Context().Done()
		go func() { <-requestDone; stop() }()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(updateInstallResponse{Version: prepared.Version, ResultPath: resultPath})
	})
}
