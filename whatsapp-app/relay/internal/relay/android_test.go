package relay

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThePhoneAppIsOfferedOnlyWhenItsFileAndHashAreThere(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DownloadsDir: dir}}
	get := func() (int, string) {
		w := httptest.NewRecorder()
		s.handleUpdateAndroid(w, httptest.NewRequest("GET", "/api/update/android", nil))
		return w.Code, w.Body.String()
	}
	if code, _ := get(); code != http.StatusNoContent {
		t.Fatalf("nothing there: %d", code)
	}
	os.WriteFile(filepath.Join(dir, "android.json"), []byte(`{"version":"0.1.0","version_code":1000,"file":"Dash_0.1.0.apk","sha256":"`+strings.Repeat("a", 64)+`"}`), 0o600)
	if code, _ := get(); code != http.StatusNoContent {
		t.Fatalf("no apk yet: %d", code)
	}
	os.WriteFile(filepath.Join(dir, "Dash_0.1.0.apk"), []byte("apk"), 0o600)
	os.WriteFile(filepath.Join(dir, "WA Relay_1.2.26_x64-setup.exe"), []byte("exe"), 0o600)
	code, body := get()
	if code != 200 || !strings.Contains(body, `"version_code":1000`) {
		t.Fatalf("offer: %d %s", code, body)
	}
	// The APK never counts as a Windows installer.
	if name, _, _ := s.latestInstaller(); name != "WA Relay_1.2.26_x64-setup.exe" {
		t.Fatalf("latest installer: %q", name)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/download/Dash_0.1.0.apk", nil)
	r.SetPathValue("name", "Dash_0.1.0.apk")
	s.handleDownloadFile(w, r)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/vnd.android.package-archive" {
		t.Fatalf("download: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
}
