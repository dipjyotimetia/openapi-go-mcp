package dynamic

import "testing"

func TestValidateSource_TreatsWindowsPathsAsLocal(t *testing.T) {
	for _, src := range []string{`C:\Users\me\api.yaml`, `c:/specs/api.yaml`, `\\server\share\api.yaml`, "/abs/api.yaml", "rel/api.yaml"} {
		remote, err := validateSource(src)
		if err != nil || remote {
			t.Errorf("validateSource(%q) = remote %v, err %v; want local path", src, remote, err)
		}
	}
	for _, src := range []string{"http://example.com/api.yaml", "ftp://example.com/api.yaml"} {
		if _, err := validateSource(src); err == nil {
			t.Errorf("validateSource(%q): want rejection", src)
		}
	}
}
