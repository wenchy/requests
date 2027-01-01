package requests

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponseDownload(t *testing.T) {
	body := []byte{0, 0xff, '\r', '\n', 42}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/missing":
			http.NotFound(w, r)
		default:
			_, _ = w.Write(body)
		}
	}))
	defer server.Close()

	t.Run("binary body remains available", func(t *testing.T) {
		resp, err := Get(server.URL)
		require.NoError(t, err)

		path := filepath.Join(t.TempDir(), "data.bin")
		require.NoError(t, resp.Download(path))
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, body, got)
		assert.Equal(t, body, resp.Bytes())
	})

	t.Run("empty response", func(t *testing.T) {
		resp, err := Get(server.URL + "/empty")
		require.NoError(t, err)
		path := filepath.Join(t.TempDir(), "empty")
		require.NoError(t, resp.Download(path))
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Zero(t, info.Size())
	})

	t.Run("existing file is preserved", func(t *testing.T) {
		resp, err := Get(server.URL)
		require.NoError(t, err)
		path := filepath.Join(t.TempDir(), "existing")
		require.NoError(t, os.WriteFile(path, []byte("original"), 0o600))
		assert.ErrorIs(t, resp.Download(path), os.ErrExist)
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, "original", string(got))
	})

	t.Run("HTTP error creates no file", func(t *testing.T) {
		resp, err := Get(server.URL + "/missing")
		require.Error(t, err)
		require.Equal(t, http.StatusNotFound, resp.StatusCode())
		path := filepath.Join(t.TempDir(), "missing")
		assert.Error(t, resp.Download(path))
		assert.NoFileExists(t, path)
	})
}
