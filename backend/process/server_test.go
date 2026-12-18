package process

import (
	"testing"
)

func TestAccessURL(t *testing.T) {
	tests := []struct {
		name     string
		listen   string
		basePath string
		want     string
	}{
		{name: "wildcard ipv4", listen: ":8080", basePath: "/opsseek", want: "http://localhost:8080/opsseek/"},
		{name: "wildcard ipv6", listen: "[::]:9090", basePath: "/", want: "http://localhost:9090/"},
		{name: "explicit host", listen: "127.0.0.1:8080", basePath: "/opsseek", want: "http://127.0.0.1:8080/opsseek/"},
		{name: "explicit ipv6", listen: "[2001:db8::1]:8080", basePath: "/opsseek", want: "http://[2001:db8::1]:8080/opsseek/"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := accessURL(test.listen, test.basePath); got != test.want {
				t.Fatalf("accessURL(%q, %q) = %q, want %q", test.listen, test.basePath, got, test.want)
			}
		})
	}
}
