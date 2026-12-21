package screens

import (
	"reflect"
	"testing"
)

func TestOpenCommand(t *testing.T) {
	const target = "https://example.org/a b?x=1&y=2 ; rm -rf ~"
	cases := []struct {
		goos string
		name string
		args []string
	}{
		{"linux", "xdg-open", []string{target}},
		{"freebsd", "xdg-open", []string{target}},
		{"darwin", "open", []string{target}},
		{"windows", "rundll32", []string{"url.dll,FileProtocolHandler", target}},
	}
	for _, c := range cases {
		name, args := openCommand(c.goos, target)
		if name != c.name || !reflect.DeepEqual(args, c.args) {
			t.Errorf("%s: got %q %q, want %q %q", c.goos, name, args, c.name, c.args)
		}
		// The target is exactly one argument: no shell, no splitting.
		if args[len(args)-1] != target {
			t.Errorf("%s: target is not the last single argument", c.goos)
		}
	}
}
