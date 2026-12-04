package pluginapi

import "testing"

func TestIsSensitiveKeyAuthBoundaries(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"author", false},
		{"authors", false},
		{"author_name", false},
		{"auth", true},
		{"auth_token", true},
		{"x-auth", true},
		{"authorization", true},
		{"oauth", true},
		{"oauth2_client", true},
	}
	for _, tc := range cases {
		if got := IsSensitiveKey(tc.key); got != tc.want {
			t.Errorf("IsSensitiveKey(%q) = %v, want %v", tc.key, got, tc.want)
		}
	}
}
