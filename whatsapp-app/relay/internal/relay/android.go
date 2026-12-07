package relay

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The phone app is an APK in the downloads folder, beside the Windows installers but never mixed up with
// them. Its build writes android.json there, naming the newest APK, its version and its SHA-256, and the
// app asks /api/update/android for that to update itself.

type androidRelease struct {
	Version     string `json:"version"`
	VersionCode int64  `json:"version_code"`
	File        string `json:"file"`
	SHA256      string `json:"sha256"`
}

var sha256Hex = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

func (s *Server) phoneApps() []os.DirEntry {
	if s.cfg.DownloadsDir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.cfg.DownloadsDir)
	if err != nil {
		return nil
	}
	var out []os.DirEntry
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".apk") {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func (s *Server) androidLatest() (androidRelease, bool) {
	var rel androidRelease
	if s.cfg.DownloadsDir == "" {
		return rel, false
	}
	raw, err := os.ReadFile(filepath.Join(s.cfg.DownloadsDir, "android.json"))
	if err != nil || json.Unmarshal(raw, &rel) != nil {
		return rel, false
	}
	if rel.VersionCode <= 0 || !sha256Hex.MatchString(rel.SHA256) {
		return rel, false
	}
	for _, e := range s.phoneApps() {
		if e.Name() == rel.File {
			return rel, true
		}
	}
	return rel, false
}

// handleUpdateAndroid tells the phone app the newest APK; 204 when there is none.
func (s *Server) handleUpdateAndroid(w http.ResponseWriter, r *http.Request) {
	rel, ok := s.androidLatest()
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}
