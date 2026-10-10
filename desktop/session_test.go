package main

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSharedProfileKeepsWorkbenchSessionsSeparate(t *testing.T) {
	a, b := testDesktop(t, 2025), testDesktop(t, 2025)
	a.origin, b.origin = nativeOrigin, nativeOrigin
	a.host, b.host = "wails.localhost", "wails.localhost"
	jar, _ := cookiejar.New(nil)
	for _, d := range []*desktop{a, b} {
		response := request(d, "GET", "/desktop/session", "", "")
		origin, _ := url.Parse(d.origin)
		jar.SetCookies(origin, response.Result().Cookies())
	}
	if a.sessionCookieName() == b.sessionCookieName() {
		t.Fatal("cookie still shared across ports")
	}
	for _, d := range []*desktop{a, b} {
		origin, _ := url.Parse(d.origin)
		r := httptest.NewRequest("GET", d.origin+"/desktop/settings", nil)
		for _, cookie := range jar.Cookies(origin) {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("another tab overwrote session: %d %s", w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", a.origin+"/desktop/settings", nil)
	r.AddCookie(&http.Cookie{Name: a.sessionCookieName(), Value: b.token})
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "会话") {
		t.Fatal("foreign tab token accepted")
	}
}
