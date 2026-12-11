package buildkit

import "testing"

// A tmpfs mount's size is read from BuildKit's options, never dropped.
func TestTmpfsSize(t *testing.T) {
	for _, tc := range []struct {
		opts []string
		size int64
		bad  bool
	}{
		{opts: []string{"nosuid"}},
		{opts: []string{"nosuid", "ro", "size=8388608"}, size: 8 << 20},
		{opts: []string{"size=x"}, bad: true},
		{opts: []string{"size=-1"}, bad: true},
	} {
		size, err := tmpfsSize(tc.opts)
		if (err != nil) != tc.bad || size != tc.size {
			t.Errorf("%q: %d, %v", tc.opts, size, err)
		}
	}
}
