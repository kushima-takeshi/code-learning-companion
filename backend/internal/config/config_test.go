package config

import "testing"

func TestNotificationAPIURL(t *testing.T) {
	const callback = "http://localhost:8080/auth/github/callback"
	for _, tc := range []struct {
		name, override, callback, want string
	}{
		{"callback origin", "", callback, "http://localhost:8080"},
		{"override with base path", "https://api.example/public/", callback, "https://api.example/public/"},
		{"relative override", "/api", callback, ""},
		{"query in override", "https://api.example/?token=x", callback, ""},
		{"invalid callback origin", "", "/auth/github/callback", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := notificationAPIURL(tc.override, tc.callback)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("API公開URL = %q, err = %v, want %q", got, err, tc.want)
			}
		})
	}
}
