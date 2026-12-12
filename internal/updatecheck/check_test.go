package updatecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckReportsNewerReleaseWithoutTrustingRemoteURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"tag_name":"v1.0.0","html_url":"https://attacker.invalid/","published_at":"2026-08-14T00:00:00Z"}`))
	}))
	defer server.Close()
	result, err := (Checker{HTTP: server.Client(), Endpoint: server.URL}).Check(context.Background(), "1.0.0-beta.1")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Available || result.LatestVersion != "1.0.0" || result.ReleaseURL != ReleasePageURL {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestCheckNoStableRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	const current = "1.0.0-beta.1"
	info, err := (Checker{HTTP: server.Client(), Endpoint: server.URL}).Check(context.Background(), current)
	if err != nil || info.Available || info.CurrentVersion != current || info.LatestVersion != "" || info.PublishedAt != "" || info.ReleaseURL != ReleasePageURL {
		t.Fatalf("unexpected empty release response: %#v %v", info, err)
	}
}

func TestCheckDoesNotHideFailures(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusOK} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("not a release"))
			}))
			defer server.Close()
			if _, err := (Checker{HTTP: server.Client(), Endpoint: server.URL}).Check(context.Background(), "1.0.0"); err == nil {
				t.Fatalf("invalid HTTP %d response must fail", status)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Checker{Endpoint: "http://127.0.0.1/"}).Check(ctx, "1.0.0"); err == nil {
		t.Fatal("cancelled request must fail")
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		left, right string
		want        int
	}{{"v1.0.0", "1.0.0-beta.1", 1}, {"1.0.0-beta.2", "1.0.0-beta.1", 1}, {"1.0.0", "1.0.0", 0}, {"0.9.9", "1.0.0", -1}}
	for _, item := range cases {
		got, err := compareVersions(item.left, item.right)
		if err != nil || got != item.want {
			t.Fatalf("compareVersions(%q,%q)=%d,%v; want %d", item.left, item.right, got, err, item.want)
		}
	}
}
